package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const (
	// deliveryTimeout is the per-request HTTP timeout for webhook delivery.
	deliveryTimeout = 10 * time.Second

	// Retry backoff delays — total window is 1s + 5s + 30s = 36s.
	retryDelay1 = 1 * time.Second
	retryDelay2 = 5 * time.Second
	retryDelay3 = 30 * time.Second
)

var retryDelays = []time.Duration{retryDelay1, retryDelay2, retryDelay3}

// deliveryStatus represents the outcome of a single webhook delivery attempt.
type deliveryStatus string

const (
	statusSuccess deliveryStatus = "success"
	statusFailed  deliveryStatus = "failed"
	statusRetry   deliveryStatus = "retry"
)

// WebhookPayload is the JSON body sent in every webhook POST.
type WebhookPayload struct {
	ID        string      `json:"id"`         // unique delivery ID
	EventType string      `json:"event_type"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data"`
}

// Dispatcher handles webhook delivery with HMAC signing and retry logic.
type Dispatcher struct {
	registry   *Registry
	httpClient *http.Client
	db         *pgxpool.Pool
	logger     *zap.Logger
}

// NewDispatcher creates a Dispatcher wired to the given registry and database pool.
func NewDispatcher(registry *Registry, db *pgxpool.Pool, logger *zap.Logger) *Dispatcher {
	return &Dispatcher{
		registry: registry,
		db:       db,
		logger:   logger,
		httpClient: &http.Client{
			Timeout: deliveryTimeout,
		},
	}
}

// Dispatch sends event to the given webhook endpoint.
// It signs the request body with HMAC-SHA256 using webhook.Secret and includes
// the signature in the X-Webhook-Signature header.
// On transient failure it retries up to 3 times with exponential backoff
// (1s, 5s, 30s). Each attempt is recorded in the webhook_deliveries table.
func (d *Dispatcher) Dispatch(ctx context.Context, webhook Webhook, event events.Event) error {
	deliveryID := uuid.NewString()

	payload := WebhookPayload{
		ID:        deliveryID,
		EventType: event.Type,
		Timestamp: event.Timestamp,
		Data:      event.Payload,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("webhooks.Dispatch: marshal payload: %w", err)
	}

	sig := computeHMAC(webhook.Secret, body)

	var (
		lastErr    error
		lastStatus int
	)

	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			d.logger.Info("webhook retry",
				zap.String("webhook_id", webhook.ID),
				zap.String("delivery_id", deliveryID),
				zap.Int("attempt", attempt+1),
				zap.Duration("backoff", retryDelays[attempt-1]),
			)
			// Respect context cancellation during backoff sleep.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryDelays[attempt-1]):
			}
		}

		statusCode, err := d.deliver(ctx, webhook.URL, sig, body)
		if err == nil && statusCode >= 200 && statusCode < 300 {
			d.recordDelivery(ctx, deliveryID, webhook.ID, event.Type, statusCode, statusSuccess, "")
			d.logger.Info("webhook delivered",
				zap.String("webhook_id", webhook.ID),
				zap.String("url", webhook.URL),
				zap.String("event_type", event.Type),
				zap.Int("status_code", statusCode),
				zap.Int("attempt", attempt+1),
			)
			return nil
		}

		// Record failure/retry attempt.
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		} else {
			errMsg = fmt.Sprintf("non-2xx status: %d", statusCode)
		}

		lastErr = fmt.Errorf("%s", errMsg)
		lastStatus = statusCode

		status := statusRetry
		if attempt == 2 {
			status = statusFailed
		}
		d.recordDelivery(ctx, deliveryID, webhook.ID, event.Type, lastStatus, status, errMsg)

		d.logger.Warn("webhook delivery attempt failed",
			zap.String("webhook_id", webhook.ID),
			zap.String("url", webhook.URL),
			zap.String("event_type", event.Type),
			zap.Int("status_code", statusCode),
			zap.Int("attempt", attempt+1),
			zap.String("error", errMsg),
		)
	}

	d.logger.Error("webhook delivery failed after all retries",
		zap.String("webhook_id", webhook.ID),
		zap.String("url", webhook.URL),
		zap.String("event_type", event.Type),
		zap.Error(lastErr),
	)
	return fmt.Errorf("webhooks.Dispatch: all 3 attempts failed for webhook %s: %w", webhook.ID, lastErr)
}

// DispatchToAll looks up all active webhooks subscribed to event.Type and
// dispatches the event to each one concurrently. Errors are logged; a failure
// on one webhook does not prevent delivery to others.
func (d *Dispatcher) DispatchToAll(ctx context.Context, event events.Event) {
	webhooks, err := d.registry.FindActive(ctx, event.Type)
	if err != nil {
		d.logger.Error("webhooks.DispatchToAll: FindActive failed",
			zap.String("event_type", event.Type),
			zap.Error(err),
		)
		return
	}

	if len(webhooks) == 0 {
		return
	}

	d.logger.Debug("dispatching event to webhooks",
		zap.String("event_type", event.Type),
		zap.Int("webhook_count", len(webhooks)),
	)

	for _, wh := range webhooks {
		wh := wh // capture for goroutine
		go func() {
			if err := d.Dispatch(ctx, wh, event); err != nil {
				d.logger.Error("webhook dispatch failed",
					zap.String("webhook_id", wh.ID),
					zap.String("tenant_id", wh.TenantID),
					zap.Error(err),
				)
			}
		}()
	}
}

// deliver makes a single HTTP POST to url with the signed body.
// Returns (statusCode, nil) on a network-level success (including non-2xx).
// Returns (0, err) on a transport-level failure (DNS failure, timeout, etc.).
func (d *Dispatcher) deliver(ctx context.Context, url, signature string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", "sha256="+signature)
	req.Header.Set("User-Agent", "ecommerce-webhook/1.0")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()

	return resp.StatusCode, nil
}

// computeHMAC returns the hex-encoded HMAC-SHA256 of body using secret.
func computeHMAC(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMAC returns true if the provided signature matches the HMAC of body
// computed with secret. Use this on the receiving side to validate deliveries.
func VerifyHMAC(secret, signature string, body []byte) bool {
	expected := "sha256=" + computeHMAC(secret, body)
	return hmac.Equal([]byte(expected), []byte(signature))
}

// recordDelivery persists a webhook delivery attempt to the database.
// It is best-effort: failures are only logged.
func (d *Dispatcher) recordDelivery(
	ctx context.Context,
	deliveryID, webhookID, eventType string,
	statusCode int,
	status deliveryStatus,
	errMsg string,
) {
	const q = `
	INSERT INTO webhook_deliveries
		(id, webhook_id, event_type, status_code, status, error_message)
	VALUES ($1, $2, $3, $4, $5, $6)
	ON CONFLICT (id) DO UPDATE SET
		status       = EXCLUDED.status,
		status_code  = EXCLUDED.status_code,
		error_message = EXCLUDED.error_message
	`
	_, err := d.db.Exec(ctx, q,
		deliveryID, webhookID, eventType,
		statusCode, string(status), errMsg,
	)
	if err != nil {
		d.logger.Warn("webhooks: failed to record delivery",
			zap.String("delivery_id", deliveryID),
			zap.Error(err),
		)
	}
}

// ListDeliveries returns the delivery history for a given webhook ID.
func (d *Dispatcher) ListDeliveries(ctx context.Context, webhookID string) ([]DeliveryRecord, error) {
	const q = `
	SELECT id, webhook_id, event_type, status_code, status, error_message, created_at
	FROM   webhook_deliveries
	WHERE  webhook_id = $1
	ORDER  BY created_at DESC
	LIMIT  100
	`
	rows, err := d.db.Query(ctx, q, webhookID)
	if err != nil {
		return nil, fmt.Errorf("webhooks.ListDeliveries: %w", err)
	}
	defer rows.Close()

	var out []DeliveryRecord
	for rows.Next() {
		var r DeliveryRecord
		if err := rows.Scan(
			&r.ID, &r.WebhookID, &r.EventType,
			&r.StatusCode, &r.Status, &r.ErrorMessage, &r.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("webhooks.ListDeliveries: scan: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeliveryRecord is a single row from webhook_deliveries.
type DeliveryRecord struct {
	ID           string    `json:"id"`
	WebhookID    string    `json:"webhook_id"`
	EventType    string    `json:"event_type"`
	StatusCode   int       `json:"status_code"`
	Status       string    `json:"status"`
	ErrorMessage string    `json:"error_message,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

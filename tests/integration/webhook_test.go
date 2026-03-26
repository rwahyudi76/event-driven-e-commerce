package integration_test

// webhook_test.go — integration tests for the end-to-end webhook delivery flow.
//
// Scenario:
//   - A tenant registers a webhook URL.
//   - An order.confirmed domain event is dispatched.
//   - The test server (acting as the tenant endpoint) receives and validates
//     the delivery including the HMAC-SHA256 signature.
//   - An unsubscribed event type must NOT be delivered.
//
// No real database is used; webhook state is held in-memory.
//
// Run:  go test ./tests/integration/ -run TestWebhook -v -timeout 30s

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// In-memory webhook registry (simplified)
// ---------------------------------------------------------------------------

type inMemWebhook struct {
	ID       string
	URL      string
	Events   []string
	Secret   string
	IsActive bool
}

type inMemRegistry struct {
	mu       sync.Mutex
	webhooks map[string]*inMemWebhook
}

func newInMemRegistry() *inMemRegistry {
	return &inMemRegistry{webhooks: make(map[string]*inMemWebhook)}
}

func (r *inMemRegistry) register(id, url, secret string, events []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.webhooks[id] = &inMemWebhook{
		ID: id, URL: url, Events: events, Secret: secret, IsActive: true,
	}
}

func (r *inMemRegistry) findActive(eventType string) []*inMemWebhook {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*inMemWebhook
	for _, wh := range r.webhooks {
		if !wh.IsActive {
			continue
		}
		for _, e := range wh.Events {
			if e == eventType {
				out = append(out, wh)
				break
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Minimal in-memory dispatcher
// ---------------------------------------------------------------------------

type webhookPayloadDTO struct {
	ID        string         `json:"id"`
	EventType string         `json:"event_type"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data"`
}

// dispatchWebhook delivers payload to url and signs it with secret.
// Returns the HTTP status code or an error.
func dispatchWebhook(client *http.Client, url, secret string, payload webhookPayloadDTO) (int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", sig)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestWebhook_E2E_OrderConfirmed_Received(t *testing.T) {
	// Arrange — test server acting as the tenant's webhook endpoint.
	var received atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	reg := newInMemRegistry()
	reg.register("wh-e2e-1", srv.URL+"/hook", "signing-secret", []string{"order.confirmed"})

	payload := webhookPayloadDTO{
		ID:        "delivery-e2e-1",
		EventType: "order.confirmed",
		Timestamp: time.Now().UTC(),
		Data:      map[string]any{"order_id": "o-e2e-1"},
	}

	// Act — find matching webhooks and dispatch.
	matched := reg.findActive("order.confirmed")
	for _, wh := range matched {
		code, err := dispatchWebhook(http.DefaultClient, wh.URL, wh.Secret, payload)
		if err != nil {
			t.Errorf("dispatch error: %v", err)
			continue
		}
		if code != http.StatusOK {
			t.Errorf("expected 200, got %d", code)
		}
	}

	// Assert — endpoint received exactly one delivery.
	if received.Load() != 1 {
		t.Errorf("expected 1 delivery, got %d", received.Load())
	}
}

func TestWebhook_HMAC_Valid(t *testing.T) {
	// Arrange — capture the X-Webhook-Signature header and verify it.
	secret := "hmac-test-secret-32bytes-long!!"
	var capturedSig string
	var capturedBody []byte
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		capturedSig = r.Header.Get("X-Webhook-Signature")
		buf := new(bytes.Buffer)
		buf.ReadFrom(r.Body) //nolint:errcheck
		capturedBody = buf.Bytes()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	payload := webhookPayloadDTO{
		ID:        "delivery-hmac",
		EventType: "order.confirmed",
		Timestamp: time.Now().UTC(),
		Data:      map[string]any{"order_id": "o-hmac"},
	}

	// Act
	_, err := dispatchWebhook(http.DefaultClient, srv.URL, secret, payload)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	// Assert — re-compute expected signature and compare.
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(capturedBody)
	expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if capturedSig != expectedSig {
		t.Errorf("HMAC mismatch:\n  want: %s\n  got:  %s", expectedSig, capturedSig)
	}
}

func TestWebhook_UnsubscribedEvent_NotReceived(t *testing.T) {
	// Arrange — webhook subscribes to order.confirmed only.
	var received atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	reg := newInMemRegistry()
	reg.register("wh-e2e-2", srv.URL+"/hook", "secret", []string{"order.confirmed"})

	// Act — dispatch an order.cancelled event (not subscribed).
	matched := reg.findActive("order.cancelled")
	for _, wh := range matched {
		_, _ = dispatchWebhook(http.DefaultClient, wh.URL, wh.Secret, webhookPayloadDTO{
			ID: "delivery-unsub", EventType: "order.cancelled",
			Timestamp: time.Now().UTC(), Data: map[string]any{},
		})
	}

	// Allow any async goroutines to settle.
	time.Sleep(50 * time.Millisecond)

	// Assert — test server must not have received anything.
	if received.Load() != 0 {
		t.Errorf("expected 0 deliveries for unsubscribed event, got %d", received.Load())
	}
}

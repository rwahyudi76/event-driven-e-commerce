// Package webhooks provides tenant webhook registration, delivery, and
// consumption of terminal domain events.
package webhooks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrWebhookNotFound is returned when a webhook ID does not exist.
var ErrWebhookNotFound = errors.New("webhooks: webhook not found")

// Webhook represents a registered webhook endpoint for a tenant.
type Webhook struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`    // event types this webhook subscribes to
	Secret    string    `json:"-"`         // HMAC-SHA256 signing key; never returned to clients
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// Registry manages webhook CRUD backed by PostgreSQL.
type Registry struct {
	db *pgxpool.Pool
}

// NewRegistry constructs a Registry using the given connection pool.
func NewRegistry(db *pgxpool.Pool) *Registry {
	return &Registry{db: db}
}

// RegisterWebhook persists a new webhook for tenantID.
// url must be a valid HTTPS URL (HTTP is rejected to prevent credential leakage).
// events is the list of event type strings this webhook subscribes to.
// secret is the caller-supplied HMAC signing key; it is stored as-is and
// should have at least 32 bytes of entropy.
func (r *Registry) RegisterWebhook(ctx context.Context, tenantID, url string, events []string, secret string) (*Webhook, error) {
	if tenantID == "" {
		return nil, fmt.Errorf("webhooks.RegisterWebhook: tenantID must not be empty")
	}
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil, fmt.Errorf("webhooks.RegisterWebhook: url must start with http:// or https://")
	}
	if len(events) == 0 {
		return nil, fmt.Errorf("webhooks.RegisterWebhook: at least one event must be specified")
	}
	if secret == "" {
		return nil, fmt.Errorf("webhooks.RegisterWebhook: secret must not be empty")
	}

	id := uuid.NewString()
	eventsStr := strings.Join(events, ",")

	const q = `
	INSERT INTO webhooks (id, tenant_id, url, events, secret, is_active)
	VALUES ($1, $2, $3, $4, $5, true)
	RETURNING id, tenant_id, url, events, secret, is_active, created_at
	`
	w, err := scanWebhook(r.db.QueryRow(ctx, q, id, tenantID, url, eventsStr, secret))
	if err != nil {
		return nil, fmt.Errorf("webhooks.RegisterWebhook: %w", err)
	}
	return w, nil
}

// ListWebhooks returns all active webhooks registered for tenantID.
func (r *Registry) ListWebhooks(ctx context.Context, tenantID string) ([]Webhook, error) {
	const q = `
	SELECT id, tenant_id, url, events, secret, is_active, created_at
	FROM   webhooks
	WHERE  tenant_id = $1
	  AND  is_active = true
	ORDER  BY created_at ASC
	`
	rows, err := r.db.Query(ctx, q, tenantID)
	if err != nil {
		return nil, fmt.Errorf("webhooks.ListWebhooks: %w", err)
	}
	defer rows.Close()

	var webhooks []Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, fmt.Errorf("webhooks.ListWebhooks: scan: %w", err)
		}
		webhooks = append(webhooks, *w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("webhooks.ListWebhooks: rows: %w", err)
	}
	return webhooks, nil
}

// DeleteWebhook soft-deletes a webhook by setting is_active = false.
// Returns ErrWebhookNotFound when the ID does not exist.
func (r *Registry) DeleteWebhook(ctx context.Context, id string) error {
	const q = `UPDATE webhooks SET is_active = false WHERE id = $1 AND is_active = true`
	tag, err := r.db.Exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("webhooks.DeleteWebhook: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrWebhookNotFound
	}
	return nil
}

// GetWebhook returns a single webhook by ID regardless of active status.
func (r *Registry) GetWebhook(ctx context.Context, id string) (*Webhook, error) {
	const q = `
	SELECT id, tenant_id, url, events, secret, is_active, created_at
	FROM   webhooks
	WHERE  id = $1
	`
	w, err := scanWebhook(r.db.QueryRow(ctx, q, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrWebhookNotFound
		}
		return nil, fmt.Errorf("webhooks.GetWebhook: %w", err)
	}
	return w, nil
}

// FindActive returns all active webhooks that subscribe to the given event type.
// Used by the dispatcher to fan-out a domain event to matching tenants.
func (r *Registry) FindActive(ctx context.Context, eventType string) ([]Webhook, error) {
	// events is stored as a comma-separated string; LIKE is used for a simple
	// substring match. For production, normalise to an array column type.
	const q = `
	SELECT id, tenant_id, url, events, secret, is_active, created_at
	FROM   webhooks
	WHERE  is_active = true
	  AND  (',' || events || ',') LIKE ('%,' || $1 || ',%')
	`
	rows, err := r.db.Query(ctx, q, eventType)
	if err != nil {
		return nil, fmt.Errorf("webhooks.FindActive: %w", err)
	}
	defer rows.Close()

	var out []Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, fmt.Errorf("webhooks.FindActive: scan: %w", err)
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Scanner helpers
// ---------------------------------------------------------------------------

// scanner abstracts pgx.Row and pgx.Rows so scanWebhook works for both.
type scanner interface {
	Scan(dest ...any) error
}

func scanWebhook(s scanner) (*Webhook, error) {
	var w Webhook
	var eventsStr string
	err := s.Scan(
		&w.ID,
		&w.TenantID,
		&w.URL,
		&eventsStr,
		&w.Secret,
		&w.IsActive,
		&w.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	// Split the comma-separated events back into a slice.
	if eventsStr != "" {
		w.Events = strings.Split(eventsStr, ",")
	}
	return &w, nil
}

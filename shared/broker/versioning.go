package broker

import (
	"encoding/json"
	"fmt"
	"sync"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// ValidatorFunc validates and optionally transforms a raw event payload.
// Returning a non-nil error causes the message to be NACKed.
type ValidatorFunc func(payload json.RawMessage) error

// MigratorFunc upgrades an event from one version to the next.
// It receives the raw payload and returns the migrated payload bytes.
type MigratorFunc func(raw json.RawMessage) (json.RawMessage, error)

// VersionedEnvelope is the on-wire format that adds an explicit version field
// alongside the standard event envelope. Consumers should unmarshal into this
// before further processing when they need version-aware deserialization.
type VersionedEnvelope struct {
	events.Event
	SchemaVersion int             `json:"schema_version"`
	RawPayload    json.RawMessage `json:"raw_payload,omitempty"`
}

// schemaKey identifies a specific event type + version pair in the registry.
type schemaKey struct {
	eventType string
	version   int
}

// SchemaRegistry maps (eventType, version) → validator and optional migrator.
type SchemaRegistry struct {
	mu         sync.RWMutex
	validators map[schemaKey]ValidatorFunc
	migrators  map[schemaKey]MigratorFunc // migrator from version N → N+1
}

// NewSchemaRegistry creates an empty SchemaRegistry.
func NewSchemaRegistry() *SchemaRegistry {
	return &SchemaRegistry{
		validators: make(map[schemaKey]ValidatorFunc),
		migrators:  make(map[schemaKey]MigratorFunc),
	}
}

// RegisterValidator attaches a ValidatorFunc for a specific eventType and version.
func (r *SchemaRegistry) RegisterValidator(eventType string, version int, fn ValidatorFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.validators[schemaKey{eventType, version}] = fn
}

// RegisterMigrator attaches a MigratorFunc that upgrades eventType from fromVersion
// to fromVersion+1.
func (r *SchemaRegistry) RegisterMigrator(eventType string, fromVersion int, fn MigratorFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.migrators[schemaKey{eventType, fromVersion}] = fn
}

// Validate runs the registered validator for (eventType, version), if any.
// Returns nil if no validator is registered (permissive by default).
func (r *SchemaRegistry) Validate(eventType string, version int, payload json.RawMessage) error {
	r.mu.RLock()
	fn, ok := r.validators[schemaKey{eventType, version}]
	r.mu.RUnlock()
	if !ok {
		return nil // no schema registered — allow through
	}
	if err := fn(payload); err != nil {
		return fmt.Errorf("schema validation failed for %s v%d: %w", eventType, version, err)
	}
	return nil
}

// MigrateEvent upgrades the payload of an event from its current version to
// targetVersion by chaining registered MigratorFuncs. Returns the migrated
// raw payload or an error if a migration step is missing.
func (r *SchemaRegistry) MigrateEvent(e VersionedEnvelope, targetVersion int) (json.RawMessage, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	current := e.SchemaVersion
	raw := e.RawPayload
	if raw == nil {
		var err error
		raw, err = json.Marshal(e.Payload)
		if err != nil {
			return nil, fmt.Errorf("MigrateEvent: marshal source payload: %w", err)
		}
	}

	for current < targetVersion {
		fn, ok := r.migrators[schemaKey{e.Type, current}]
		if !ok {
			return nil, fmt.Errorf("MigrateEvent: no migrator for %s v%d → v%d",
				e.Type, current, current+1)
		}
		var err error
		raw, err = fn(raw)
		if err != nil {
			return nil, fmt.Errorf("MigrateEvent: migration v%d→v%d for %s: %w",
				current, current+1, e.Type, err)
		}
		current++
	}

	return raw, nil
}

// WrapVersioned wraps an existing Event in a VersionedEnvelope with the
// provided schema version. Use when publishing events that should carry
// explicit schema metadata.
func WrapVersioned(e events.Event, schemaVersion int) VersionedEnvelope {
	payload, _ := json.Marshal(e.Payload)
	return VersionedEnvelope{
		Event:         e,
		SchemaVersion: schemaVersion,
		RawPayload:    payload,
	}
}

// UnwrapVersioned deserialises bytes into a VersionedEnvelope. The RawPayload
// field retains the original bytes so callers can unmarshal into a typed struct.
func UnwrapVersioned(data []byte) (VersionedEnvelope, error) {
	var env VersionedEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return VersionedEnvelope{}, fmt.Errorf("UnwrapVersioned: %w", err)
	}
	// Back-fill RawPayload from Payload if the publisher didn't set it.
	if env.RawPayload == nil && env.Payload != nil {
		b, _ := json.Marshal(env.Payload)
		env.RawPayload = b
	}
	return env, nil
}

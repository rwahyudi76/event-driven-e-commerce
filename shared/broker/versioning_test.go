package broker

import (
	"encoding/json"
	"errors"
	"testing"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// ---------------------------------------------------------------------------
// SchemaRegistry / versioning tests
// ---------------------------------------------------------------------------

func TestVersioning_V1_Deserialize(t *testing.T) {
	// Arrange — wrap a v1 event in a VersionedEnvelope and unwrap it.
	ev := events.NewEvent("order.created", "corr-v1", map[string]any{"order_id": "o-1"})
	env := WrapVersioned(ev, 1)

	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal VersionedEnvelope: %v", err)
	}

	// Act
	got, err := UnwrapVersioned(data)

	// Assert
	if err != nil {
		t.Fatalf("UnwrapVersioned: %v", err)
	}
	if got.SchemaVersion != 1 {
		t.Errorf("expected SchemaVersion=1, got %d", got.SchemaVersion)
	}
	if got.Type != "order.created" {
		t.Errorf("expected event type 'order.created', got %q", got.Type)
	}
	if len(got.RawPayload) == 0 {
		t.Error("expected RawPayload to be populated after UnwrapVersioned")
	}
}

func TestVersioning_MigrateV1toV2(t *testing.T) {
	// Arrange — register a migrator that adds a "schema_v" field.
	reg := NewSchemaRegistry()
	reg.RegisterMigrator("order.created", 1, func(raw json.RawMessage) (json.RawMessage, error) {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		m["schema_v"] = 2
		return json.Marshal(m)
	})

	ev := events.NewEvent("order.created", "corr-migrate", map[string]any{"order_id": "o-2"})
	env := WrapVersioned(ev, 1)

	// Act
	migrated, err := reg.MigrateEvent(env, 2)

	// Assert
	if err != nil {
		t.Fatalf("MigrateEvent v1→v2: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(migrated, &result); err != nil {
		t.Fatalf("unmarshal migrated payload: %v", err)
	}
	if result["schema_v"] != float64(2) {
		t.Errorf("expected schema_v=2 in migrated payload, got %v", result["schema_v"])
	}
}

func TestVersioning_UnknownVersion_Error(t *testing.T) {
	// Arrange — no migrator registered for v1→v2; migration must return an error.
	reg := NewSchemaRegistry()

	ev := events.NewEvent("payment.completed", "corr-unknown", nil)
	env := WrapVersioned(ev, 1)

	// Act
	_, err := reg.MigrateEvent(env, 2)

	// Assert — error expected because no migrator is registered.
	if err == nil {
		t.Error("expected error for unknown migration step, got nil")
	}
}

func TestVersioning_Validate_RegisteredAndPasses(t *testing.T) {
	// Arrange — register a validator that accepts non-empty payloads.
	reg := NewSchemaRegistry()
	reg.RegisterValidator("product.updated", 1, func(payload json.RawMessage) error {
		if len(payload) == 0 {
			return errors.New("empty payload")
		}
		return nil
	})

	payload := json.RawMessage(`{"product_id":"p-1","price":9.99}`)

	// Act
	err := reg.Validate("product.updated", 1, payload)

	// Assert
	if err != nil {
		t.Errorf("expected validation to pass, got %v", err)
	}
}

func TestVersioning_Validate_FailsOnInvalidPayload(t *testing.T) {
	// Arrange — validator rejects empty payloads.
	reg := NewSchemaRegistry()
	reg.RegisterValidator("product.updated", 1, func(payload json.RawMessage) error {
		if len(payload) == 0 {
			return errors.New("payload must not be empty")
		}
		return nil
	})

	// Act
	err := reg.Validate("product.updated", 1, json.RawMessage(""))

	// Assert
	if err == nil {
		t.Error("expected validation error for empty payload, got nil")
	}
}

func TestVersioning_NoValidator_PermissiveByDefault(t *testing.T) {
	// Arrange — no validator registered for this type+version.
	reg := NewSchemaRegistry()

	// Act
	err := reg.Validate("unknown.event", 99, json.RawMessage("{}"))

	// Assert — permissive by default (no registered validator = pass)
	if err != nil {
		t.Errorf("expected nil when no validator registered, got %v", err)
	}
}

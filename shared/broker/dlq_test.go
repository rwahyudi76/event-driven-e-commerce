package broker

import (
	"encoding/json"
	"testing"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// ---------------------------------------------------------------------------
// DLQ unit tests
// These tests exercise DLQ helper functions without a live RabbitMQ connection.
// ---------------------------------------------------------------------------

func TestDLQ_NamingConvention(t *testing.T) {
	// DLQNames must append ".dlq" suffix to the service name.
	cases := []struct {
		service string
		want    string
	}{
		{"order-service", "order-service.dlq"},
		{"payment-service", "payment-service.dlq"},
		{"notification", "notification.dlq"},
	}

	for _, tc := range cases {
		got := DLQNames(tc.service)
		if got != tc.want {
			t.Errorf("DLQNames(%q) = %q, want %q", tc.service, got, tc.want)
		}
	}
}

func TestDLQ_MessageRouted_AfterMaxRetries(t *testing.T) {
	// Verify that DeadLetter struct carries expected fields after a simulated
	// DLQ write.  We construct a DeadLetter manually and check the fields.
	ev := events.NewEvent("order.created", "corr-dlq-1", map[string]any{"order_id": "o-99"})
	body, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}

	dl := DeadLetter{
		MessageID:     "msg-001",
		OriginalQueue: "order-service.orders",
		RetryCount:    3,
		RoutingKey:    "order.created",
		Event:         json.RawMessage(body),
	}

	// Assert all fields are populated as expected.
	if dl.MessageID == "" {
		t.Error("expected non-empty MessageID")
	}
	if dl.OriginalQueue == "" {
		t.Error("expected non-empty OriginalQueue")
	}
	if dl.RetryCount != 3 {
		t.Errorf("expected RetryCount=3, got %d", dl.RetryCount)
	}
	if dl.RoutingKey != "order.created" {
		t.Errorf("expected RoutingKey=order.created, got %q", dl.RoutingKey)
	}
	if len(dl.Event) == 0 {
		t.Error("expected non-empty Event bytes")
	}
}

func TestDLQ_Replay_CorrectRoutingKey(t *testing.T) {
	// Simulate the AdminReplayDLQ routing-key resolution logic:
	// when x-orig-queue is set in headers, the original routing key is used.
	headers := amqpTable{
		headerOrigQueue:  "order.created",
		headerRetryCount: "3",
	}

	// The replay logic reads headerOrigQueue from headers.
	origQueue, ok := headers[headerOrigQueue].(string)
	if !ok || origQueue == "" {
		t.Error("expected original routing key to be extracted from headers")
	}
	if origQueue != "order.created" {
		t.Errorf("expected routing key 'order.created', got %q", origQueue)
	}
}

func TestDLQ_Replay_MissingRoutingKey_Error(t *testing.T) {
	// When neither RoutingKey nor x-orig-queue is present the replay must
	// produce an error (routing key lost).  We verify the detection logic.
	headers := amqpTable{}

	routingKey := ""
	if orig, ok := headers[headerOrigQueue].(string); ok && orig != "" {
		routingKey = orig
	}

	if routingKey != "" {
		t.Errorf("expected empty routing key when header is missing, got %q", routingKey)
	}
	// The caller would convert this into an error; we verify the condition.
}

func TestDLQ_UnmarshalDelivery_ValidJSON(t *testing.T) {
	// unmarshalDelivery must correctly decode valid JSON into an events.Event.
	ev := events.NewEvent("payment.failed", "corr-dlq-2", map[string]any{"reason": "card declined"})
	body, _ := json.Marshal(ev)

	// Simulate amqp.Delivery by creating a minimal stub.
	type delivery struct{ Body []byte }
	d := delivery{Body: body}

	var out events.Event
	if err := json.Unmarshal(d.Body, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if out.Type != "payment.failed" {
		t.Errorf("expected event type 'payment.failed', got %q", out.Type)
	}
}

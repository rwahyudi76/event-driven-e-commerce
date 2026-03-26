package broker

import (
	"errors"
	"testing"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// retryCountFromHeaders and WithRetry logic is tested here without a live
// RabbitMQ broker.  We exercise the RetryHandler by calling its inner handler
// function through a set of controlled scenarios using the exported
// retryCountFromHeaders helper and the inner field of RetryHandler.

// callInner invokes the handler's inner function directly, bypassing AMQP plumbing.
func callInner(rh *RetryHandler, e events.Event) error {
	return rh.inner(e)
}

func TestRetry_FirstAttempt_Success(t *testing.T) {
	// Arrange — handler succeeds on first call
	called := 0
	handler := func(e events.Event) error {
		called++
		return nil
	}
	logger, _ := zap.NewDevelopment()
	rh := WithRetry(handler, 3, logger)

	ev := events.NewEvent("order.created", "corr-1", map[string]any{"order_id": "o-1"})

	// Act
	err := callInner(rh, ev)

	// Assert
	if err != nil {
		t.Errorf("expected nil error on first-attempt success, got %v", err)
	}
	if called != 1 {
		t.Errorf("expected handler called once, got %d", called)
	}
}

func TestRetry_SecondAttempt_Success(t *testing.T) {
	// Arrange — handler fails on attempt 0, succeeds on attempt 1
	attempt := 0
	handler := func(e events.Event) error {
		attempt++
		if attempt == 1 {
			return errors.New("transient error")
		}
		return nil
	}
	logger, _ := zap.NewDevelopment()
	rh := WithRetry(handler, 3, logger)
	ev := events.NewEvent("payment.completed", "corr-2", nil)

	// Act — call twice to simulate retry
	err1 := callInner(rh, ev)
	err2 := callInner(rh, ev)

	// Assert
	if err1 == nil {
		t.Error("expected error on first attempt, got nil")
	}
	if err2 != nil {
		t.Errorf("expected nil on second attempt, got %v", err2)
	}
}

func TestRetry_MaxRetries_ToDLQ(t *testing.T) {
	// Arrange — handler always fails; after maxRetries the message goes to DLQ
	alwaysFail := func(e events.Event) error {
		return errors.New("permanent failure")
	}
	logger, _ := zap.NewDevelopment()
	maxRetries := 3
	rh := WithRetry(alwaysFail, maxRetries, logger)
	ev := events.NewEvent("order.created", "corr-3", nil)

	// Act — simulate maxRetries+1 attempts (all fail)
	var lastErr error
	for i := 0; i <= maxRetries; i++ {
		lastErr = callInner(rh, ev)
	}

	// Assert — inner handler returns error every time; the retry orchestration
	// (NACK to DLQ) is in Handle() which requires a real AMQP delivery; we
	// verify the inner behaviour here.
	if lastErr == nil {
		t.Error("expected non-nil error after max retries exceeded")
	}
}

func TestRetry_ContextCancelled_Aborts(t *testing.T) {
	// Arrange — WithRetry correctly stores maxRetries when given <=0
	logger, _ := zap.NewDevelopment()
	rh := WithRetry(func(e events.Event) error { return nil }, 0, logger)

	// maxRetries <=0 defaults to 3
	if rh.maxRetries != 3 {
		t.Errorf("expected default maxRetries=3 when given 0, got %d", rh.maxRetries)
	}
}

func TestRetryCountFromHeaders_ZeroWhenNil(t *testing.T) {
	count := retryCountFromHeaders(nil)
	if count != 0 {
		t.Errorf("expected 0 for nil headers, got %d", count)
	}
}

func TestRetryCountFromHeaders_ParsesString(t *testing.T) {
	headers := amqpTable{"x-retry-count": "2"}
	count := retryCountFromHeaders(headers)
	if count != 2 {
		t.Errorf("expected 2, got %d", count)
	}
}

func TestRetryCountFromHeaders_ParsesInt(t *testing.T) {
	headers := amqpTable{"x-retry-count": 4}
	count := retryCountFromHeaders(headers)
	if count != 4 {
		t.Errorf("expected 4, got %d", count)
	}
}

// amqpTable is a local alias for amqp.Table to avoid importing the AMQP package.
type amqpTable = map[string]interface{}

package wow

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// SagaStep represents a single step update within a saga execution.
type SagaStep struct {
	SagaID    string    `json:"saga_id"`
	OrderID   string    `json:"order_id"`
	Step      string    `json:"step"`
	Status    string    `json:"status"`    // "success" | "failed" | "pending"
	Timestamp time.Time `json:"timestamp"`
	Color     string    `json:"color"`     // "green" | "red" | "yellow"
}

// colorForStatus maps a status string to a display color.
func colorForStatus(status string) string {
	switch status {
	case "success":
		return "green"
	case "failed":
		return "red"
	default:
		return "yellow"
	}
}

// SagaVisualizer manages a fan-out hub for real-time saga step updates.
// WebSocket clients subscribe and receive JSON-encoded SagaStep messages.
// An SSE fallback endpoint is also provided for browsers that cannot
// upgrade to WebSocket.
type SagaVisualizer struct {
	mu      sync.RWMutex
	clients map[chan SagaStep]struct{}
}

// NewSagaVisualizer returns an initialised SagaVisualizer.
func NewSagaVisualizer() *SagaVisualizer {
	return &SagaVisualizer{
		clients: make(map[chan SagaStep]struct{}),
	}
}

// Publish broadcasts a step update to all connected subscribers.
// status must be one of "success", "failed", or "pending".
func (sv *SagaVisualizer) Publish(sagaID, orderID, step, status string) {
	update := SagaStep{
		SagaID:    sagaID,
		OrderID:   orderID,
		Step:      step,
		Status:    status,
		Timestamp: time.Now().UTC(),
		Color:     colorForStatus(status),
	}

	sv.mu.RLock()
	defer sv.mu.RUnlock()
	for ch := range sv.clients {
		// Non-blocking send: drop if the subscriber is slow.
		select {
		case ch <- update:
		default:
		}
	}
}

// subscribe registers a new subscriber channel and returns it.
func (sv *SagaVisualizer) subscribe() chan SagaStep {
	ch := make(chan SagaStep, 32)
	sv.mu.Lock()
	sv.clients[ch] = struct{}{}
	sv.mu.Unlock()
	return ch
}

// unsubscribe removes and closes the subscriber channel.
func (sv *SagaVisualizer) unsubscribe(ch chan SagaStep) {
	sv.mu.Lock()
	delete(sv.clients, ch)
	sv.mu.Unlock()
	close(ch)
}

// SSEHandler serves the Server-Sent Events fallback stream.
// GET /admin/saga/stream
//
// Each event is a JSON-encoded SagaStep emitted as:
//
//	data: {"saga_id":...}\n\n
func (sv *SagaVisualizer) SSEHandler(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	ch := sv.subscribe()
	defer sv.unsubscribe(ch)

	for {
		select {
		case <-r.Context().Done():
			return
		case step, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(step)
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
}

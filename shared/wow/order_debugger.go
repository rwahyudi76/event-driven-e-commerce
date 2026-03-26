package wow

import (
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// OrderEvent is one observable step in an order's processing timeline.
type OrderEvent struct {
	Timestamp      time.Time       `json:"timestamp"`
	Service        string          `json:"service"`
	EventType      string          `json:"event_type"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	ProcessingMs   int64           `json:"processing_ms"`
}

// Swimlane groups timeline events by service for rendering.
type Swimlane struct {
	Service string       `json:"service"`
	Events  []OrderEvent `json:"events"`
}

// OrderTimeline is the full timeline response for a single order.
type OrderTimeline struct {
	OrderID   string       `json:"order_id"`
	Events    []OrderEvent `json:"events"`
	Swimlanes []Swimlane   `json:"swimlanes"`
	StartedAt time.Time    `json:"started_at"`
	Duration  string       `json:"duration"`
}

// OrderDebugger collects and serves the per-order event timeline.
type OrderDebugger struct {
	mu     sync.RWMutex
	orders map[string][]OrderEvent // orderID → events
}

// NewOrderDebugger returns an initialised OrderDebugger.
func NewOrderDebugger() *OrderDebugger {
	return &OrderDebugger{orders: make(map[string][]OrderEvent)}
}

// Record appends an event to the order's timeline. Call this inside every
// service handler that processes an event for the given order.
func (od *OrderDebugger) Record(orderID, service, eventType string, payload any, processingMs int64) {
	var raw json.RawMessage
	if payload != nil {
		raw, _ = json.Marshal(payload)
	}
	ev := OrderEvent{
		Timestamp:    time.Now().UTC(),
		Service:      service,
		EventType:    eventType,
		Payload:      raw,
		ProcessingMs: processingMs,
	}

	od.mu.Lock()
	od.orders[orderID] = append(od.orders[orderID], ev)
	od.mu.Unlock()
}

// Timeline builds the complete timeline and swimlane data for one order.
func (od *OrderDebugger) Timeline(orderID string) (OrderTimeline, bool) {
	od.mu.RLock()
	evts, ok := od.orders[orderID]
	od.mu.RUnlock()
	if !ok {
		return OrderTimeline{}, false
	}

	// Sort chronologically.
	sorted := make([]OrderEvent, len(evts))
	copy(sorted, evts)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Timestamp.Before(sorted[j].Timestamp)
	})

	// Build swimlanes grouped by service.
	laneMap := make(map[string]*Swimlane)
	for _, e := range sorted {
		if laneMap[e.Service] == nil {
			laneMap[e.Service] = &Swimlane{Service: e.Service}
		}
		laneMap[e.Service].Events = append(laneMap[e.Service].Events, e)
	}
	lanes := make([]Swimlane, 0, len(laneMap))
	for _, l := range laneMap {
		lanes = append(lanes, *l)
	}
	sort.Slice(lanes, func(i, j int) bool { return lanes[i].Service < lanes[j].Service })

	tl := OrderTimeline{
		OrderID:   orderID,
		Events:    sorted,
		Swimlanes: lanes,
	}
	if len(sorted) > 0 {
		tl.StartedAt = sorted[0].Timestamp
		last := sorted[len(sorted)-1].Timestamp
		tl.Duration = last.Sub(sorted[0].Timestamp).String()
	}
	return tl, true
}

// TimelineHandler handles GET /admin/orders/:id/timeline
func (od *OrderDebugger) TimelineHandler(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "id")
	if orderID == "" {
		http.Error(w, "order id required", http.StatusBadRequest)
		return
	}
	tl, ok := od.Timeline(orderID)
	if !ok {
		http.Error(w, "order not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tl)
}

package wow

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// Pricing constants: all values in USD micro-dollars per unit.
const (
	ComputeRatePerMs  = 0.000_002  // $0.000002 per ms of compute
	MessageRatePerMsg = 0.000_001  // $0.000001 per message
	QueryRatePerQuery = 0.000_005  // $0.000005 per DB query
)

// ServiceSample is a single timing observation recorded for one service
// while processing an order.
type ServiceSample struct {
	Service       string        `json:"service"`
	ProcessingMs  int64         `json:"processing_ms"`
	MessageCount  int           `json:"message_count"`
	DBQueryCount  int           `json:"db_query_count"`
}

// OrderCost is the aggregated cost breakdown for a single order.
type OrderCost struct {
	OrderID      string           `json:"order_id"`
	Samples      []ServiceSample  `json:"samples"`
	ComputeUSD   float64          `json:"compute_usd"`
	MessagesUSD  float64          `json:"messages_usd"`
	QueriesUSD   float64          `json:"queries_usd"`
	TotalUSD     float64          `json:"total_usd"`
	RecordedAt   time.Time        `json:"recorded_at"`
}

// CostCalculator tracks per-order cost data and provides HTTP endpoints.
type CostCalculator struct {
	mu     sync.RWMutex
	orders map[string]*OrderCost
}

// NewCostCalculator returns an initialised CostCalculator.
func NewCostCalculator() *CostCalculator {
	return &CostCalculator{orders: make(map[string]*OrderCost)}
}

// Record adds a ServiceSample to the order's cost ledger. Call this from
// each service handler once it finishes processing the order.
func (cc *CostCalculator) Record(orderID string, sample ServiceSample) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	order, ok := cc.orders[orderID]
	if !ok {
		order = &OrderCost{OrderID: orderID, RecordedAt: time.Now().UTC()}
		cc.orders[orderID] = order
	}
	order.Samples = append(order.Samples, sample)
	cc.recalculate(order)
}

// recalculate recomputes the total cost from all samples. Must hold write lock.
func (cc *CostCalculator) recalculate(o *OrderCost) {
	var compute, messages, queries float64
	for _, s := range o.Samples {
		compute += float64(s.ProcessingMs) * ComputeRatePerMs
		messages += float64(s.MessageCount) * MessageRatePerMsg
		queries += float64(s.DBQueryCount) * QueryRatePerQuery
	}
	o.ComputeUSD = compute
	o.MessagesUSD = messages
	o.QueriesUSD = queries
	o.TotalUSD = compute + messages + queries
}

// Get returns the cost breakdown for a single order.
func (cc *CostCalculator) Get(orderID string) (OrderCost, bool) {
	cc.mu.RLock()
	defer cc.mu.RUnlock()
	o, ok := cc.orders[orderID]
	if !ok {
		return OrderCost{}, false
	}
	return *o, true
}

// CostSummary is the average cost breakdown across all tracked orders.
type CostSummary struct {
	OrderCount     int     `json:"order_count"`
	AvgComputeUSD  float64 `json:"avg_compute_usd"`
	AvgMessagesUSD float64 `json:"avg_messages_usd"`
	AvgQueriesUSD  float64 `json:"avg_queries_usd"`
	AvgTotalUSD    float64 `json:"avg_total_usd"`
}

// Summary returns average costs across all recorded orders.
func (cc *CostCalculator) Summary() CostSummary {
	cc.mu.RLock()
	defer cc.mu.RUnlock()
	n := len(cc.orders)
	if n == 0 {
		return CostSummary{}
	}
	var sumC, sumM, sumQ, sumT float64
	for _, o := range cc.orders {
		sumC += o.ComputeUSD
		sumM += o.MessagesUSD
		sumQ += o.QueriesUSD
		sumT += o.TotalUSD
	}
	fn := float64(n)
	return CostSummary{
		OrderCount:     n,
		AvgComputeUSD:  sumC / fn,
		AvgMessagesUSD: sumM / fn,
		AvgQueriesUSD:  sumQ / fn,
		AvgTotalUSD:    sumT / fn,
	}
}

// -- HTTP handlers ----------------------------------------------------------

// OrderCostHandler handles GET /admin/costs?order_id=X
func (cc *CostCalculator) OrderCostHandler(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "order_id")
	if orderID == "" {
		orderID = r.URL.Query().Get("order_id")
	}
	if orderID == "" {
		http.Error(w, "order_id required", http.StatusBadRequest)
		return
	}
	cost, ok := cc.Get(orderID)
	if !ok {
		http.Error(w, "order not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(cost)
}

// SummaryHandler handles GET /admin/costs/summary
func (cc *CostCalculator) SummaryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(cc.Summary())
}

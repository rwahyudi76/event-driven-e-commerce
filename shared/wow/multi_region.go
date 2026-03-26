package wow

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// RegionLink configures artificial latency between two services,
// simulating a cross-region network hop.
type RegionLink struct {
	FromService string        `json:"from_service"`
	ToService   string        `json:"to_service"`
	LatencyMs   int           `json:"latency_ms"`
}

// MultiRegionSim injects configurable inter-service latency to simulate
// multi-region deployments during local development and demos.
type MultiRegionSim struct {
	mu    sync.RWMutex
	links map[string]RegionLink // key: from+to
}

// NewMultiRegionSim returns an empty simulator.
func NewMultiRegionSim() *MultiRegionSim {
	return &MultiRegionSim{links: make(map[string]RegionLink)}
}

func linkKey(from, to string) string { return from + "->" + to }

// Configure sets the artificial latency between two services.
// Set latencyMs to 0 to remove the delay.
func (mrs *MultiRegionSim) Configure(from, to string, latencyMs int) {
	key := linkKey(from, to)
	mrs.mu.Lock()
	defer mrs.mu.Unlock()
	if latencyMs <= 0 {
		delete(mrs.links, key)
		return
	}
	mrs.links[key] = RegionLink{
		FromService: from,
		ToService:   to,
		LatencyMs:   latencyMs,
	}
}

// Delay blocks for the configured latency between from and to services.
// If no link is configured the call returns immediately.
func (mrs *MultiRegionSim) Delay(from, to string) {
	mrs.mu.RLock()
	link, ok := mrs.links[linkKey(from, to)]
	mrs.mu.RUnlock()
	if !ok || link.LatencyMs <= 0 {
		return
	}
	time.Sleep(time.Duration(link.LatencyMs) * time.Millisecond)
}

// Links returns a snapshot of all configured region links.
func (mrs *MultiRegionSim) Links() []RegionLink {
	mrs.mu.RLock()
	defer mrs.mu.RUnlock()
	out := make([]RegionLink, 0, len(mrs.links))
	for _, l := range mrs.links {
		out = append(out, l)
	}
	return out
}

// Middleware returns a chi-compatible middleware that injects the configured
// outbound latency for requests originating from fromService.
// Pass toService as the upstream destination this middleware is guarding.
func (mrs *MultiRegionSim) Middleware(fromService, toService string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mrs.Delay(fromService, toService)
			next.ServeHTTP(w, r)
		})
	}
}

// -- HTTP handlers ----------------------------------------------------------

type regionConfigRequest struct {
	FromService string `json:"from_service"`
	ToService   string `json:"to_service"`
	LatencyMs   int    `json:"latency_ms"`
}

// ConfigHandler handles POST /admin/regions/config
func (mrs *MultiRegionSim) ConfigHandler(w http.ResponseWriter, r *http.Request) {
	var req regionConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.FromService == "" || req.ToService == "" {
		http.Error(w, "from_service and to_service are required", http.StatusBadRequest)
		return
	}
	mrs.Configure(req.FromService, req.ToService, req.LatencyMs)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "configured"})
}

// LinksHandler handles GET /admin/regions/links — returns all active links.
func (mrs *MultiRegionSim) LinksHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(mrs.Links())
}

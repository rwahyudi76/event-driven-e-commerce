package wow

import (
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// EdgeKey uniquely identifies a directed service-to-service edge via an event.
type EdgeKey struct {
	Publisher string
	EventType string
	Consumer  string
}

// Edge represents a directed dependency between two services through an event.
type Edge struct {
	Publisher   string  `json:"publisher"`
	EventType   string  `json:"event_type"`
	Consumer    string  `json:"consumer"`
	MessageRate float64 `json:"message_rate_per_min"`
}

// DependencyGraph auto-discovers service relationships from Publish/Consume
// calls and exposes them as a JSON graph.
type DependencyGraph struct {
	mu       sync.RWMutex
	edges    map[EdgeKey]*edgeStat
	services map[string]struct{}
}

type edgeStat struct {
	count     atomic.Int64
	windowStart time.Time
}

// NewDependencyGraph returns an initialised DependencyGraph.
func NewDependencyGraph() *DependencyGraph {
	return &DependencyGraph{
		edges:    make(map[EdgeKey]*edgeStat),
		services: make(map[string]struct{}),
	}
}

// RecordPublish registers that publisher sent eventType.
func (dg *DependencyGraph) RecordPublish(publisher, eventType string) {
	dg.mu.Lock()
	dg.services[publisher] = struct{}{}
	dg.mu.Unlock()
	// Edges are fully registered when a consumer is known; nothing else needed here.
}

// RecordConsume registers that consumer received eventType published by publisher.
// Call this in the consumer's handler so relationships are auto-discovered.
func (dg *DependencyGraph) RecordConsume(publisher, eventType, consumer string) {
	key := EdgeKey{Publisher: publisher, EventType: eventType, Consumer: consumer}

	dg.mu.Lock()
	stat, ok := dg.edges[key]
	if !ok {
		stat = &edgeStat{windowStart: time.Now()}
		dg.edges[key] = stat
	}
	dg.services[publisher] = struct{}{}
	dg.services[consumer] = struct{}{}
	dg.mu.Unlock()

	stat.count.Add(1)
}

// GraphSnapshot is the JSON-serialisable view of the dependency graph.
type GraphSnapshot struct {
	Nodes []string `json:"nodes"`
	Edges []Edge   `json:"edges"`
}

// Snapshot builds a point-in-time view of the graph with per-minute rates.
func (dg *DependencyGraph) Snapshot() GraphSnapshot {
	dg.mu.RLock()
	defer dg.mu.RUnlock()

	nodes := make([]string, 0, len(dg.services))
	for svc := range dg.services {
		nodes = append(nodes, svc)
	}

	edges := make([]Edge, 0, len(dg.edges))
	now := time.Now()
	for key, stat := range dg.edges {
		elapsed := now.Sub(stat.windowStart).Minutes()
		rate := 0.0
		if elapsed > 0 {
			rate = float64(stat.count.Load()) / elapsed
		}
		edges = append(edges, Edge{
			Publisher:   key.Publisher,
			EventType:   key.EventType,
			Consumer:    key.Consumer,
			MessageRate: rate,
		})
	}

	return GraphSnapshot{Nodes: nodes, Edges: edges}
}

// DependenciesHandler handles GET /admin/dependencies
func (dg *DependencyGraph) DependenciesHandler(w http.ResponseWriter, r *http.Request) {
	snap := dg.Snapshot()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(snap)
}

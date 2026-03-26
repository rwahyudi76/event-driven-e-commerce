package wow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// SlotColor identifies a deployment slot.
type SlotColor string

const (
	SlotBlue  SlotColor = "blue"
	SlotGreen SlotColor = "green"
)

// DeploymentSlot describes one side of a blue-green pair.
type DeploymentSlot struct {
	Color     SlotColor `json:"color"`
	Address   string    `json:"address"`   // e.g. "service-blue:8080"
	HealthURL string    `json:"health_url"` // GET endpoint returning 200 when healthy
	Active    bool      `json:"active"`
}

// BGController manages blue-green traffic switching for a named service.
type BGController struct {
	mu          sync.RWMutex
	slots       map[SlotColor]*DeploymentSlot
	active      SlotColor
	draining    bool
	httpClient  *http.Client
}

// NewBGController returns a controller with blue initially active.
func NewBGController(blue, green DeploymentSlot) *BGController {
	blue.Active = true
	green.Active = false
	return &BGController{
		slots: map[SlotColor]*DeploymentSlot{
			SlotBlue:  &blue,
			SlotGreen: &green,
		},
		active:     SlotBlue,
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// Drain signals in-flight request handling to stop accepting new work.
// drainTimeout is how long to wait for in-flight requests before proceeding.
// In practice the caller should close a channel or use a context to quiesce
// the consumer loop; here we model it as a configurable sleep.
func (bg *BGController) Drain(ctx context.Context, drainTimeout time.Duration) error {
	bg.mu.Lock()
	bg.draining = true
	bg.mu.Unlock()

	select {
	case <-time.After(drainTimeout):
	case <-ctx.Done():
		return ctx.Err()
	}

	bg.mu.Lock()
	bg.draining = false
	bg.mu.Unlock()
	return nil
}

// HealthCheck probes the health endpoint of slot color.
// Returns nil if the slot reports healthy.
func (bg *BGController) HealthCheck(color SlotColor) error {
	bg.mu.RLock()
	slot, ok := bg.slots[color]
	bg.mu.RUnlock()
	if !ok {
		return fmt.Errorf("unknown slot: %s", color)
	}

	resp, err := bg.httpClient.Get(slot.HealthURL)
	if err != nil {
		return fmt.Errorf("health check failed for %s: %w", color, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check for %s returned %d", color, resp.StatusCode)
	}
	return nil
}

// Switch routes traffic to newActive after verifying the slot is healthy.
// Drain is expected to have been called before Switch.
func (bg *BGController) Switch(ctx context.Context, newActive SlotColor) error {
	if err := bg.HealthCheck(newActive); err != nil {
		return fmt.Errorf("cannot switch: %w", err)
	}

	bg.mu.Lock()
	defer bg.mu.Unlock()

	for _, s := range bg.slots {
		s.Active = (s.Color == newActive)
	}
	bg.active = newActive
	return nil
}

// Rollback switches back to the opposite slot without a health check
// (rollback is used when the new slot is already known to be bad).
func (bg *BGController) Rollback() {
	bg.mu.Lock()
	defer bg.mu.Unlock()

	if bg.active == SlotBlue {
		bg.slots[SlotBlue].Active = false
		bg.slots[SlotGreen].Active = true
		bg.active = SlotGreen
	} else {
		bg.slots[SlotGreen].Active = false
		bg.slots[SlotBlue].Active = true
		bg.active = SlotBlue
	}
}

// ActiveAddress returns the address of the currently active slot.
func (bg *BGController) ActiveAddress() string {
	bg.mu.RLock()
	defer bg.mu.RUnlock()
	return bg.slots[bg.active].Address
}

// StatusHandler handles GET /admin/deploy/status
func (bg *BGController) StatusHandler(w http.ResponseWriter, r *http.Request) {
	bg.mu.RLock()
	payload := struct {
		Active   SlotColor                  `json:"active"`
		Draining bool                       `json:"draining"`
		Slots    map[SlotColor]*DeploymentSlot `json:"slots"`
	}{
		Active:   bg.active,
		Draining: bg.draining,
		Slots:    bg.slots,
	}
	bg.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(payload)
}

// SwitchHandler handles POST /admin/deploy/switch { "color": "green" }
func (bg *BGController) SwitchHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Color SlotColor `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if err := bg.Switch(r.Context(), req.Color); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"active": string(req.Color)})
}

// RollbackHandler handles POST /admin/deploy/rollback
func (bg *BGController) RollbackHandler(w http.ResponseWriter, r *http.Request) {
	bg.Rollback()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"active": string(bg.active)})
}

package wow

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const lagAlertThreshold = 100

// QueueLag holds the current depth of a single RabbitMQ queue.
type QueueLag struct {
	Queue       string    `json:"queue"`
	Service     string    `json:"service"`
	MessagesReady int     `json:"messages_ready"`
	Alert       bool      `json:"alert"`
	SampledAt   time.Time `json:"sampled_at"`
}

// LagReport is the response payload returned by the lag HTTP handler.
type LagReport struct {
	Queues    []QueueLag `json:"queues"`
	Alerts    int        `json:"alerts"`
	SampledAt time.Time  `json:"sampled_at"`
}

// ConsumerLagMonitor queries the RabbitMQ Management HTTP API.
type ConsumerLagMonitor struct {
	managementURL string // e.g. "http://localhost:15672"
	username      string
	password      string
	client        *http.Client
	// queueToService maps RabbitMQ queue name → logical service name.
	queueToService map[string]string
}

// NewConsumerLagMonitor returns a monitor pointing at the RabbitMQ management API.
// queueServiceMap maps queue names to their owning service names.
func NewConsumerLagMonitor(
	managementURL, username, password string,
	queueServiceMap map[string]string,
) *ConsumerLagMonitor {
	return &ConsumerLagMonitor{
		managementURL:  managementURL,
		username:       username,
		password:       password,
		client:         &http.Client{Timeout: 5 * time.Second},
		queueToService: queueServiceMap,
	}
}

// rmqQueue is a partial unmarshal of the RabbitMQ management API queue object.
type rmqQueue struct {
	Name          string `json:"name"`
	MessagesReady int    `json:"messages_ready"`
}

// Fetch queries the RabbitMQ management API and returns current lag per queue.
func (clm *ConsumerLagMonitor) Fetch() (LagReport, error) {
	url := fmt.Sprintf("%s/api/queues", clm.managementURL)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return LagReport{}, err
	}
	req.SetBasicAuth(clm.username, clm.password)

	resp, err := clm.client.Do(req)
	if err != nil {
		return LagReport{}, fmt.Errorf("rabbitmq management API unreachable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return LagReport{}, fmt.Errorf("management API returned %d: %s", resp.StatusCode, body)
	}

	var rmqQueues []rmqQueue
	if err := json.NewDecoder(resp.Body).Decode(&rmqQueues); err != nil {
		return LagReport{}, err
	}

	now := time.Now().UTC()
	report := LagReport{SampledAt: now}

	for _, q := range rmqQueues {
		service, ok := clm.queueToService[q.Name]
		if !ok {
			service = "unknown"
		}
		alert := q.MessagesReady > lagAlertThreshold
		if alert {
			report.Alerts++
		}
		report.Queues = append(report.Queues, QueueLag{
			Queue:         q.Name,
			Service:       service,
			MessagesReady: q.MessagesReady,
			Alert:         alert,
			SampledAt:     now,
		})
	}

	return report, nil
}

// LagHandler handles GET /admin/lag
func (clm *ConsumerLagMonitor) LagHandler(w http.ResponseWriter, r *http.Request) {
	report, err := clm.Fetch()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	status := http.StatusOK
	if report.Alerts > 0 {
		// Still return 200 but include alert signals in the JSON body.
		// Callers should inspect the `alerts` field.
		status = http.StatusOK
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(report)
}

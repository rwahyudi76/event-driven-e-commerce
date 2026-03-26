package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Status represents the health state of a single dependency.
type Status string

const (
	StatusOK   Status = "ok"
	StatusDown Status = "down"
)

// Dependency describes the health of one external system.
type Dependency struct {
	Name    string        `json:"name"`
	Status  Status        `json:"status"`
	Latency string        `json:"latency,omitempty"`
	Error   string        `json:"error,omitempty"`
}

// Response is the JSON body returned by the health endpoint.
type Response struct {
	Status       Status       `json:"status"`
	Dependencies []Dependency `json:"dependencies"`
	Timestamp    time.Time    `json:"timestamp"`
}

// Checker holds the optional infrastructure clients to probe.
type Checker struct {
	db     *pgxpool.Pool
	rdb    *redis.Client
	broker BrokerPinger
}

// BrokerPinger is satisfied by broker.Client.
type BrokerPinger interface {
	Ping() error
}

// New creates a health Checker. All arguments are optional — pass nil to skip
// that dependency check.
func New(db *pgxpool.Pool, rdb *redis.Client, broker BrokerPinger) *Checker {
	return &Checker{db: db, rdb: rdb, broker: broker}
}

// Handler returns an http.HandlerFunc that performs liveness + readiness checks
// and responds with a JSON health report.
func (c *Checker) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		overall := StatusOK
		deps := make([]Dependency, 0, 3)

		// PostgreSQL
		if c.db != nil {
			d := c.checkDB(ctx)
			deps = append(deps, d)
			if d.Status == StatusDown {
				overall = StatusDown
			}
		}

		// Redis
		if c.rdb != nil {
			d := c.checkRedis(ctx)
			deps = append(deps, d)
			if d.Status == StatusDown {
				overall = StatusDown
			}
		}

		// RabbitMQ
		if c.broker != nil {
			d := c.checkBroker()
			deps = append(deps, d)
			if d.Status == StatusDown {
				overall = StatusDown
			}
		}

		resp := Response{
			Status:       overall,
			Dependencies: deps,
			Timestamp:    time.Now().UTC(),
		}

		statusCode := http.StatusOK
		if overall == StatusDown {
			statusCode = http.StatusServiceUnavailable
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func (c *Checker) checkDB(ctx context.Context) Dependency {
	start := time.Now()
	if err := c.db.Ping(ctx); err != nil {
		return Dependency{Name: "postgres", Status: StatusDown, Error: err.Error()}
	}
	return Dependency{
		Name:    "postgres",
		Status:  StatusOK,
		Latency: time.Since(start).String(),
	}
}

func (c *Checker) checkRedis(ctx context.Context) Dependency {
	start := time.Now()
	if err := c.rdb.Ping(ctx).Err(); err != nil {
		return Dependency{Name: "redis", Status: StatusDown, Error: err.Error()}
	}
	return Dependency{
		Name:    "redis",
		Status:  StatusOK,
		Latency: time.Since(start).String(),
	}
}

func (c *Checker) checkBroker() Dependency {
	start := time.Now()
	if err := c.broker.Ping(); err != nil {
		return Dependency{Name: "rabbitmq", Status: StatusDown, Error: err.Error()}
	}
	return Dependency{
		Name:    "rabbitmq",
		Status:  StatusOK,
		Latency: time.Since(start).String(),
	}
}

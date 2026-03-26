package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const cacheTTL = 5 * time.Minute

// DailyRevenue represents revenue aggregated for a single calendar day.
type DailyRevenue struct {
	Date    string  `json:"date"`
	Revenue float64 `json:"revenue"`
	Orders  int     `json:"orders"`
}

// DailyOrders represents order volume for a single calendar day.
type DailyOrders struct {
	Date   string `json:"date"`
	Orders int    `json:"orders"`
}

// TopProduct is a product ranked by total units sold.
type TopProduct struct {
	ProductID  string  `json:"product_id"`
	Name       string  `json:"name"`
	TotalSold  int     `json:"total_sold"`
	TotalRevenue float64 `json:"total_revenue"`
}

// UserCohort groups user registrations by week.
type UserCohort struct {
	Week            string `json:"week"`
	NewUsers        int    `json:"new_users"`
	OrderedInWeek   int    `json:"ordered_in_week"`
	ConversionRate  float64 `json:"conversion_rate"`
}

// Aggregator executes SQL aggregations and caches results in Redis.
type Aggregator struct {
	db    *pgxpool.Pool
	redis *redis.Client
	log   *zap.Logger
}

// NewAggregator creates an Aggregator.
func NewAggregator(db *pgxpool.Pool, rdb *redis.Client, log *zap.Logger) *Aggregator {
	return &Aggregator{db: db, redis: rdb, log: log}
}

// Revenue returns daily revenue between from and to (inclusive).
func (a *Aggregator) Revenue(ctx context.Context, from, to time.Time) ([]DailyRevenue, error) {
	key := fmt.Sprintf("analytics:revenue:%s:%s", from.Format("2006-01-02"), to.Format("2006-01-02"))
	if cached, err := a.getCache(ctx, key); err == nil {
		var result []DailyRevenue
		if json.Unmarshal(cached, &result) == nil {
			return result, nil
		}
	}

	rows, err := a.db.Query(ctx, `
		SELECT
			DATE(created_at)::text AS date,
			COALESCE(SUM(total_amount), 0) AS revenue,
			COUNT(*) AS orders
		FROM orders
		WHERE status = 'CONFIRMED'
		  AND created_at >= $1
		  AND created_at < $2 + INTERVAL '1 day'
		GROUP BY DATE(created_at)
		ORDER BY date ASC`,
		from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("analytics: revenue query: %w", err)
	}
	defer rows.Close()

	var result []DailyRevenue
	for rows.Next() {
		var r DailyRevenue
		if err := rows.Scan(&r.Date, &r.Revenue, &r.Orders); err != nil {
			return nil, err
		}
		result = append(result, r)
	}

	a.setCache(ctx, key, result) //nolint:errcheck
	return result, nil
}

// Orders returns daily order volume between from and to.
func (a *Aggregator) Orders(ctx context.Context, from, to time.Time) ([]DailyOrders, error) {
	key := fmt.Sprintf("analytics:orders:%s:%s", from.Format("2006-01-02"), to.Format("2006-01-02"))
	if cached, err := a.getCache(ctx, key); err == nil {
		var result []DailyOrders
		if json.Unmarshal(cached, &result) == nil {
			return result, nil
		}
	}

	rows, err := a.db.Query(ctx, `
		SELECT
			DATE(created_at)::text AS date,
			COUNT(*) AS orders
		FROM orders
		WHERE created_at >= $1
		  AND created_at < $2 + INTERVAL '1 day'
		GROUP BY DATE(created_at)
		ORDER BY date ASC`,
		from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("analytics: orders query: %w", err)
	}
	defer rows.Close()

	var result []DailyOrders
	for rows.Next() {
		var r DailyOrders
		if err := rows.Scan(&r.Date, &r.Orders); err != nil {
			return nil, err
		}
		result = append(result, r)
	}

	a.setCache(ctx, key, result) //nolint:errcheck
	return result, nil
}

// TopProducts returns the 10 best-selling products by units sold.
func (a *Aggregator) TopProducts(ctx context.Context) ([]TopProduct, error) {
	key := "analytics:products:top10"
	if cached, err := a.getCache(ctx, key); err == nil {
		var result []TopProduct
		if json.Unmarshal(cached, &result) == nil {
			return result, nil
		}
	}

	rows, err := a.db.Query(ctx, `
		SELECT
			oi.product_id,
			COALESCE(p.name, oi.product_id) AS name,
			SUM(oi.quantity)::int AS total_sold,
			SUM(oi.price * oi.quantity) AS total_revenue
		FROM order_items oi
		LEFT JOIN products p ON p.id = oi.product_id
		JOIN orders o ON o.id = oi.order_id AND o.status = 'CONFIRMED'
		GROUP BY oi.product_id, p.name
		ORDER BY total_sold DESC
		LIMIT 10`,
	)
	if err != nil {
		return nil, fmt.Errorf("analytics: top products query: %w", err)
	}
	defer rows.Close()

	var result []TopProduct
	for rows.Next() {
		var r TopProduct
		if err := rows.Scan(&r.ProductID, &r.Name, &r.TotalSold, &r.TotalRevenue); err != nil {
			return nil, err
		}
		result = append(result, r)
	}

	a.setCache(ctx, key, result) //nolint:errcheck
	return result, nil
}

// UserCohorts returns weekly user registration cohorts with conversion metrics.
func (a *Aggregator) UserCohorts(ctx context.Context) ([]UserCohort, error) {
	key := "analytics:users:cohorts"
	if cached, err := a.getCache(ctx, key); err == nil {
		var result []UserCohort
		if json.Unmarshal(cached, &result) == nil {
			return result, nil
		}
	}

	rows, err := a.db.Query(ctx, `
		WITH cohorts AS (
			SELECT
				DATE_TRUNC('week', u.created_at)::text AS week,
				COUNT(DISTINCT u.id) AS new_users,
				COUNT(DISTINCT o.user_id) AS ordered_in_week
			FROM users u
			LEFT JOIN orders o
				ON o.user_id = u.id
				AND DATE_TRUNC('week', o.created_at) = DATE_TRUNC('week', u.created_at)
			GROUP BY DATE_TRUNC('week', u.created_at)
		)
		SELECT
			week,
			new_users,
			ordered_in_week,
			CASE WHEN new_users > 0
				THEN ROUND((ordered_in_week::numeric / new_users) * 100, 2)
				ELSE 0
			END AS conversion_rate
		FROM cohorts
		ORDER BY week DESC
		LIMIT 26`,
	)
	if err != nil {
		return nil, fmt.Errorf("analytics: cohorts query: %w", err)
	}
	defer rows.Close()

	var result []UserCohort
	for rows.Next() {
		var r UserCohort
		if err := rows.Scan(&r.Week, &r.NewUsers, &r.OrderedInWeek, &r.ConversionRate); err != nil {
			return nil, err
		}
		result = append(result, r)
	}

	a.setCache(ctx, key, result) //nolint:errcheck
	return result, nil
}

// ---- cache helpers ---------------------------------------------------------

func (a *Aggregator) getCache(ctx context.Context, key string) ([]byte, error) {
	val, err := a.redis.Get(ctx, key).Bytes()
	if err != nil {
		return nil, err
	}
	a.log.Debug("analytics: cache hit", zap.String("key", key))
	return val, nil
}

func (a *Aggregator) setCache(ctx context.Context, key string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return a.redis.Set(ctx, key, b, cacheTTL).Err()
}

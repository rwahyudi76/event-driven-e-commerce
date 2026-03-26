package internal

import (
	"context"
	"math"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// Recommendation holds a single product suggestion with its relevance score.
type Recommendation struct {
	ProductID string  `json:"product_id"`
	Score     float64 `json:"score"`
	Reason    string  `json:"reason"`
}

// Engine performs collaborative filtering over an in-memory purchase matrix.
// The matrix maps userID → set of productIDs they have purchased.
type Engine struct {
	mu     sync.RWMutex
	// matrix[userID][productID] = purchase count
	matrix map[string]map[string]int
	db     *pgxpool.Pool
	log    *zap.Logger
}

// NewEngine creates a new recommendation engine backed by the given pool.
func NewEngine(db *pgxpool.Pool, log *zap.Logger) *Engine {
	return &Engine{
		matrix: make(map[string]map[string]int),
		db:     db,
		log:    log,
	}
}

// LoadMatrix fetches all purchase history rows from PostgreSQL and builds the
// in-memory user-product matrix. Call once at startup; call again to refresh.
func (e *Engine) LoadMatrix(ctx context.Context) error {
	rows, err := e.db.Query(ctx,
		`SELECT user_id, product_id, purchase_count FROM purchase_history`)
	if err != nil {
		return err
	}
	defer rows.Close()

	fresh := make(map[string]map[string]int)
	for rows.Next() {
		var userID, productID string
		var count int
		if err := rows.Scan(&userID, &productID, &count); err != nil {
			return err
		}
		if fresh[userID] == nil {
			fresh[userID] = make(map[string]int)
		}
		fresh[userID][productID] = count
	}

	e.mu.Lock()
	e.matrix = fresh
	e.mu.Unlock()

	e.log.Info("recommendation: matrix loaded", zap.Int("users", len(fresh)))
	return nil
}

// RecordPurchase upserts a purchase event into the DB and updates the in-memory
// matrix. Called after order.confirmed events are consumed.
func (e *Engine) RecordPurchase(ctx context.Context, userID, productID string) error {
	_, err := e.db.Exec(ctx, `
		INSERT INTO purchase_history (user_id, product_id, purchase_count)
		VALUES ($1, $2, 1)
		ON CONFLICT (user_id, product_id)
		DO UPDATE SET purchase_count = purchase_history.purchase_count + 1,
		              updated_at = NOW()`,
		userID, productID,
	)
	if err != nil {
		return err
	}

	e.mu.Lock()
	if e.matrix[userID] == nil {
		e.matrix[userID] = make(map[string]int)
	}
	e.matrix[userID][productID]++
	e.mu.Unlock()
	return nil
}

// Recommend returns up to limit product recommendations for targetUser using
// cosine-similarity collaborative filtering.
func (e *Engine) Recommend(targetUser string, limit int) []Recommendation {
	e.mu.RLock()
	defer e.mu.RUnlock()

	targetVec, ok := e.matrix[targetUser]
	if !ok || len(targetVec) == 0 {
		// Cold start: return global bestsellers.
		return e.globalBestsellers(targetUser, limit)
	}

	// Compute cosine similarity between target and all other users.
	type scored struct {
		userID string
		sim    float64
	}
	var similarities []scored

	for userID, vec := range e.matrix {
		if userID == targetUser {
			continue
		}
		sim := cosineSimilarity(targetVec, vec)
		if sim > 0 {
			similarities = append(similarities, scored{userID, sim})
		}
	}

	sort.Slice(similarities, func(i, j int) bool {
		return similarities[i].sim > similarities[j].sim
	})

	// Aggregate weighted product scores from the top-k neighbours.
	const topK = 10
	productScores := make(map[string]float64)
	for i, s := range similarities {
		if i >= topK {
			break
		}
		for productID, count := range e.matrix[s.userID] {
			if targetVec[productID] > 0 {
				continue // user already bought this
			}
			productScores[productID] += s.sim * float64(count)
		}
	}

	recs := make([]Recommendation, 0, len(productScores))
	for pid, score := range productScores {
		recs = append(recs, Recommendation{
			ProductID: pid,
			Score:     math.Round(score*1000) / 1000,
			Reason:    "collaborative_filtering",
		})
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Score > recs[j].Score })
	if len(recs) > limit {
		recs = recs[:limit]
	}
	return recs
}

// globalBestsellers returns the most purchased products across all users,
// excluding products already bought by the target user.
func (e *Engine) globalBestsellers(excludeUser string, limit int) []Recommendation {
	totals := make(map[string]int)
	excluded := e.matrix[excludeUser]
	for _, vec := range e.matrix {
		for pid, cnt := range vec {
			if excluded[pid] == 0 {
				totals[pid] += cnt
			}
		}
	}

	recs := make([]Recommendation, 0, len(totals))
	for pid, cnt := range totals {
		recs = append(recs, Recommendation{
			ProductID: pid,
			Score:     float64(cnt),
			Reason:    "bestseller",
		})
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Score > recs[j].Score })
	if len(recs) > limit {
		recs = recs[:limit]
	}
	return recs
}

// cosineSimilarity computes the cosine similarity between two sparse vectors.
func cosineSimilarity(a, b map[string]int) float64 {
	var dot, normA, normB float64
	for k, va := range a {
		normA += float64(va) * float64(va)
		if vb, ok := b[k]; ok {
			dot += float64(va) * float64(vb)
		}
	}
	for _, vb := range b {
		normB += float64(vb) * float64(vb)
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

package cache_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// In-memory fake that implements the same contract as SessionStore without
// requiring a live Redis connection.
// ---------------------------------------------------------------------------

type fakeRedis struct {
	mu      sync.Mutex
	sets    map[string]map[string]float64 // key → member → score (sorted sets)
	strings map[string]string             // key → value (plain keys)
}

func newFakeRedis() *fakeRedis {
	return &fakeRedis{
		sets:    make(map[string]map[string]float64),
		strings: make(map[string]string),
	}
}

// fakeSessionStore mirrors the behaviour of cache.SessionStore but is
// entirely in-process. It enforces the maxSessionsPerUser=5 cap,
// the blacklist, and the active session count.
type fakeSessionStore struct {
	mu             sync.Mutex
	maxSessions    int
	sessions       map[string][]entry // userID → ordered entries (oldest first)
	blacklist      map[string]bool    // tokenHash → true
	allSessionsKey map[string]bool    // tracks which userIDs have sessions
}

type entry struct {
	tokenHash string
	expiresAt time.Time
}

func newFakeSessionStore(max int) *fakeSessionStore {
	return &fakeSessionStore{
		maxSessions:    max,
		sessions:       make(map[string][]entry),
		blacklist:      make(map[string]bool),
		allSessionsKey: make(map[string]bool),
	}
}

func (s *fakeSessionStore) Store(_ context.Context, userID, tokenHash string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	expiresAt := time.Now().Add(ttl)
	s.sessions[userID] = append(s.sessions[userID], entry{tokenHash: tokenHash, expiresAt: expiresAt})

	// Evict the oldest entry when over capacity.
	for len(s.sessions[userID]) > s.maxSessions {
		s.sessions[userID] = s.sessions[userID][1:]
	}
	s.allSessionsKey[userID] = true
	return nil
}

func (s *fakeSessionStore) Blacklist(_ context.Context, tokenHash string, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blacklist[tokenHash] = true
	return nil
}

func (s *fakeSessionStore) IsBlacklisted(_ context.Context, tokenHash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blacklist[tokenHash]
}

func (s *fakeSessionStore) DeleteAllSessions(_ context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, userID)
	delete(s.allSessionsKey, userID)
	return nil
}

func (s *fakeSessionStore) ActiveSessionCount(_ context.Context, userID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var alive []entry
	for _, e := range s.sessions[userID] {
		if e.expiresAt.After(now) {
			alive = append(alive, e)
		}
	}
	s.sessions[userID] = alive
	return int64(len(alive)), nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestMaxSessions_Evicts6th(t *testing.T) {
	// Arrange
	store := newFakeSessionStore(5)
	ctx := context.Background()
	userID := "user-abc"
	ttl := 1 * time.Hour

	// Act — store 6 tokens; the first should be evicted
	for i := 0; i < 6; i++ {
		hash := fmt.Sprintf("token-hash-%d", i)
		if err := store.Store(ctx, userID, hash, ttl); err != nil {
			t.Fatalf("Store %d: %v", i, err)
		}
	}

	// Assert — only 5 entries remain
	store.mu.Lock()
	count := len(store.sessions[userID])
	store.mu.Unlock()

	if count != 5 {
		t.Errorf("expected 5 sessions after overflow, got %d", count)
	}

	// The oldest token (token-hash-0) must have been evicted.
	store.mu.Lock()
	for _, e := range store.sessions[userID] {
		if e.tokenHash == "token-hash-0" {
			t.Error("oldest token was not evicted when max sessions exceeded")
		}
	}
	store.mu.Unlock()
}

func TestBlacklist_BlocksToken(t *testing.T) {
	// Arrange
	store := newFakeSessionStore(5)
	ctx := context.Background()
	hash := "revoked-token-hash"

	// Act
	if err := store.Blacklist(ctx, hash, time.Hour); err != nil {
		t.Fatalf("Blacklist: %v", err)
	}

	// Assert
	if !store.IsBlacklisted(ctx, hash) {
		t.Error("expected token to be blacklisted, IsBlacklisted returned false")
	}

	// A different token must not be blacklisted.
	if store.IsBlacklisted(ctx, "other-hash") {
		t.Error("unrelated token should not be blacklisted")
	}
}

func TestActiveSessionCount(t *testing.T) {
	// Arrange
	store := newFakeSessionStore(5)
	ctx := context.Background()
	userID := "user-count"

	// Act — add 3 non-expired sessions + 1 already-expired session
	for i := 0; i < 3; i++ {
		_ = store.Store(ctx, userID, fmt.Sprintf("hash-%d", i), time.Hour)
	}
	// Directly insert an already-expired entry to simulate TTL expiry.
	store.mu.Lock()
	store.sessions[userID] = append(store.sessions[userID], entry{
		tokenHash: "expired-hash",
		expiresAt: time.Now().Add(-1 * time.Second),
	})
	store.mu.Unlock()

	// Assert — ActiveSessionCount must prune expired entries.
	count, err := store.ActiveSessionCount(ctx, userID)
	if err != nil {
		t.Fatalf("ActiveSessionCount: %v", err)
	}
	if count != 3 {
		t.Errorf("expected 3 active sessions, got %d", count)
	}
}

func TestDeleteAllSessions(t *testing.T) {
	// Arrange
	store := newFakeSessionStore(5)
	ctx := context.Background()
	userID := "user-del"
	for i := 0; i < 3; i++ {
		_ = store.Store(ctx, userID, fmt.Sprintf("h%d", i), time.Hour)
	}

	// Act
	if err := store.DeleteAllSessions(ctx, userID); err != nil {
		t.Fatalf("DeleteAllSessions: %v", err)
	}

	// Assert
	count, err := store.ActiveSessionCount(ctx, userID)
	if err != nil {
		t.Fatalf("ActiveSessionCount: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 sessions after DeleteAll, got %d", count)
	}
}

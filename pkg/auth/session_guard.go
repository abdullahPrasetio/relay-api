package auth

import (
	"context"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

// DefaultSessionCacheTTL is how long a session lookup is reused. It bounds how
// long a revoked device keeps REST access; an open stream notices within one and
// a half times this value.
const DefaultSessionCacheTTL = 5 * time.Second

const guardKey = "session_guard"

// SessionLookup reports whether a session still exists and is not revoked.
type SessionLookup func(ctx context.Context, sessionID string) (bool, error)

// SessionGuard answers "is this session still active?" for every authenticated
// request, caching each answer briefly so a busy client costs one query per TTL.
type SessionGuard struct {
	lookup SessionLookup
	ttl    time.Duration

	mu        sync.Mutex
	entries   map[string]sessionEntry
	nextSweep time.Time
}

type sessionEntry struct {
	active  bool
	expires time.Time
}

// NewSessionGuard builds a guard; ttl <= 0 uses DefaultSessionCacheTTL.
func NewSessionGuard(lookup SessionLookup, ttl time.Duration) *SessionGuard {
	if ttl <= 0 {
		ttl = DefaultSessionCacheTTL
	}
	return &SessionGuard{lookup: lookup, ttl: ttl, entries: make(map[string]sessionEntry)}
}

// Active reports whether the session may still be used. Errors are not cached.
func (g *SessionGuard) Active(ctx context.Context, sessionID string) (bool, error) {
	// The entry ages from before the query, so a revocation that commits while
	// the query runs is not hidden for longer than the TTL.
	now := time.Now()
	g.mu.Lock()
	entry, ok := g.entries[sessionID]
	g.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.active, nil
	}

	active, err := g.lookup(ctx, sessionID)
	if err != nil {
		return false, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if now.After(g.nextSweep) {
		for id, e := range g.entries {
			if !now.Before(e.expires) {
				delete(g.entries, id)
			}
		}
		g.nextSweep = now.Add(g.ttl)
	}
	// A slower query that started earlier must not overwrite a newer answer.
	if current, ok := g.entries[sessionID]; !ok || current.expires.Before(now.Add(g.ttl)) {
		g.entries[sessionID] = sessionEntry{active: active, expires: now.Add(g.ttl)}
	}
	return active, nil
}

// watch calls cancel once the session is no longer active, and returns when ctx
// ends. Lookup errors keep the stream open: the access token still bounds it.
func (g *SessionGuard) watch(ctx context.Context, cancel context.CancelFunc, sessionID string) {
	ticker := time.NewTicker(g.ttl / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if active, err := g.Active(ctx, sessionID); err == nil && !active {
				cancel()
				return
			}
		}
	}
}

// StreamContext derives a context for a long-lived response from the request. It
// also ends when the caller's session is revoked, because Middleware only checks
// the session when the stream opens. The stream must call cancel when it closes.
func StreamContext(c *fiber.Ctx) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(c.UserContext())
	guard, _ := c.Locals(guardKey).(*SessionGuard)
	if claims := GetClaims(c); guard != nil && claims != nil && claims.SessionID != "" {
		go guard.watch(ctx, cancel, claims.SessionID)
	}
	return ctx, cancel
}

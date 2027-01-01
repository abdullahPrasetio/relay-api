package auth_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

// fakeSessions is a switchable session store that counts lookups.
type fakeSessions struct {
	revoked atomic.Bool
	down    atomic.Bool
	lookups atomic.Int32
}

func (f *fakeSessions) lookup(context.Context, string) (bool, error) {
	f.lookups.Add(1)
	if f.down.Load() {
		return false, errors.New("database is down")
	}
	return !f.revoked.Load(), nil
}

func guardedConfig(f *fakeSessions, ttl time.Duration) *auth.Config {
	cfg := *testCfg
	cfg.Sessions = auth.NewSessionGuard(f.lookup, ttl)
	return &cfg
}

func TestMiddleware_RevokedSessionLosesAccessAfterCacheTTL(t *testing.T) {
	sessions := &fakeSessions{}
	cfg := guardedConfig(sessions, 300*time.Millisecond)
	app := newTestApp(cfg)
	tok, err := auth.SignSession("user-1", "session-1", cfg)
	require.NoError(t, err)
	status := func() int { return bearerReq(t, app, http.MethodGet, "/protected/ping", tok).StatusCode }

	for range 20 {
		require.Equal(t, http.StatusOK, status())
	}
	assert.Less(t, sessions.lookups.Load(), int32(20), "answers must be cached")

	sessions.revoked.Store(true)
	require.Eventually(t, func() bool { return status() == http.StatusUnauthorized },
		2*time.Second, 20*time.Millisecond)
}

func TestMiddleware_SessionLookupFailureIsNotUnauthorized(t *testing.T) {
	sessions := &fakeSessions{}
	sessions.down.Store(true)
	cfg := guardedConfig(sessions, time.Minute)
	app := newTestApp(cfg)
	tok, err := auth.SignSession("user-1", "session-1", cfg)
	require.NoError(t, err)

	// 401 would make clients drop a healthy session.
	assert.Equal(t, http.StatusServiceUnavailable, bearerReq(t, app, http.MethodGet, "/protected/ping", tok).StatusCode)

	// The failure is not cached.
	sessions.down.Store(false)
	assert.Equal(t, http.StatusOK, bearerReq(t, app, http.MethodGet, "/protected/ping", tok).StatusCode)
}

func TestMiddleware_TokenWithoutSessionStillPasses(t *testing.T) {
	sessions := &fakeSessions{}
	sessions.revoked.Store(true)
	cfg := guardedConfig(sessions, time.Minute)
	tok, err := auth.Sign("user-1", nil, cfg)
	require.NoError(t, err)
	resp := bearerReq(t, newTestApp(cfg), http.MethodGet, "/protected/ping", tok)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Zero(t, sessions.lookups.Load())
}

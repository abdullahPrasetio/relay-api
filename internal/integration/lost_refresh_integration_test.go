//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/handler"
	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/route"
	"github.com/abdullahPrasetio/relay-api/internal/realtime"
	dbrepo "github.com/abdullahPrasetio/relay-api/internal/repository/db"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
	"github.com/abdullahPrasetio/relay-api/pkg/auth"
	"github.com/abdullahPrasetio/relay-api/pkg/validator"
)

// An idle app whose refresh response was lost retries with its old token and
// then only holds a stream open. That stream must last a full access token
// lifetime from the retry, because that is when the app refreshes next.
func TestStreamLastsFullLifetimeAfterLostRefreshResponse(t *testing.T) {
	const accessTTL = 6 * time.Second

	h := newKeyHarness(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, h.db.Exec(`UPDATE users SET password = ? WHERE id = ?`, string(hash), h.owner).Error)
	h.cfg.Expiry = accessTTL

	users := dbrepo.NewUserRepository(h.db)
	sessions := dbrepo.NewSessionRepository(h.db)
	h.cfg.Sessions = auth.NewSessionGuard(usecase.ActiveSessionLookup(sessions), auth.DefaultSessionCacheTTL)
	authUC := usecase.NewAuthUseCase(users, usecase.NewUserUseCase(users), sessions,
		dbrepo.NewInviteRepository(h.db), h.cfg, usecase.AuthOptions{AccessTTL: accessTTL})
	sqlDB, err := h.db.DB()
	require.NoError(t, err)

	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	v1 := app.Group("/api/v1")
	route.RegisterAuthRoutes(v1, handler.NewAuthHandler(authUC, validator.New()), h.cfg,
		func(c *fiber.Ctx) error { return c.Next() })
	route.RegisterRealtimeRoutes(v1,
		handler.NewRealtimeHandler(h.workspaceUC, silentChanges{}, realtime.NewPresenceStore(sqlDB)), h.cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.ShutdownWithTimeout(time.Second) })
	base := "http://" + ln.Addr().String() + "/api/v1"

	post := func(path string, body any) usecase.AuthTokens {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		resp, err := http.Post(base+path, "application/json", bytes.NewReader(payload))
		require.NoError(t, err)
		defer resp.Body.Close() //nolint:errcheck
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var out struct {
			Data usecase.AuthTokens `json:"data"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
		return out.Data
	}

	first := post("/auth/login", fiber.Map{"email": "keysa@example.test", "password": "password123"})
	lost := post("/auth/refresh", fiber.Map{"refreshToken": first.RefreshToken})

	// The app never saw that response; it retries when most of the token is spent.
	time.Sleep(accessTTL * 2 / 3)
	retried := post("/auth/refresh", fiber.Map{"refreshToken": first.RefreshToken})
	received := time.Now()
	require.Equal(t, lost.RefreshToken, retried.RefreshToken, "a retry must not rotate again")

	req, err := http.NewRequest(http.MethodGet, base+"/workspaces/"+h.workspaceID+"/stream", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+retried.AccessToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_, _ = io.Copy(io.Discard, resp.Body)

	// JWT times are whole seconds, so up to one second is lost to truncation.
	lasted := time.Since(received)
	t.Logf("stream lasted %s of a %s token", lasted.Round(time.Millisecond), accessTTL)
	require.Greater(t, lasted, accessTTL-1500*time.Millisecond, "the stream ended before the app would refresh")
	require.Less(t, lasted, accessTTL+2*time.Second, "the stream must still end with its token")
}

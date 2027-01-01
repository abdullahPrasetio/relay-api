//go:build integration

package integration

import (
	"bytes"
	"context"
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

type silentChanges struct{}

func (silentChanges) Listen(context.Context, string) (<-chan int64, error) {
	return make(chan int64), nil
}

// A device that is revoked, signed out, or caught reusing a refresh token loses
// REST access and its open stream within seconds, not when its token expires.
// The cache TTL is the production one.
func TestRevokedSessionLosesAccessWithinSeconds(t *testing.T) {
	h := newKeyHarness(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, h.db.Exec(`UPDATE users SET password = ? WHERE id = ?`, string(hash), h.owner).Error)

	users := dbrepo.NewUserRepository(h.db)
	sessions := dbrepo.NewSessionRepository(h.db)
	h.cfg.Sessions = auth.NewSessionGuard(usecase.ActiveSessionLookup(sessions), auth.DefaultSessionCacheTTL)
	authUC := usecase.NewAuthUseCase(users, usecase.NewUserUseCase(users), sessions,
		dbrepo.NewInviteRepository(h.db), h.cfg, usecase.AuthOptions{})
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

	call := func(method, path, token string, body any) *http.Response {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequest(method, base+path, bytes.NewReader(payload))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}
	status := func(method, path, token string, body any) int {
		resp := call(method, path, token, body)
		defer resp.Body.Close() //nolint:errcheck
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	tokensFrom := func(path string, body any) usecase.AuthTokens {
		resp := call(http.MethodPost, path, "", body)
		defer resp.Body.Close() //nolint:errcheck
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var out struct {
			Data usecase.AuthTokens `json:"data"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
		return out.Data
	}
	login := func(device string) usecase.AuthTokens {
		return tokensFrom("/auth/login", fiber.Map{
			"email": "keysa@example.test", "password": "password123", "deviceLabel": device,
		})
	}
	refresh := func(token string) usecase.AuthTokens {
		return tokensFrom("/auth/refresh", fiber.Map{"refreshToken": token})
	}
	stream := "/workspaces/" + h.workspaceID + "/stream"

	keeper := login("keeper")
	cases := []struct {
		name   string
		tokens usecase.AuthTokens
		revoke func(usecase.AuthTokens)
	}{
		{"device revoked", login("revoked"), func(tokens usecase.AuthTokens) {
			claims, err := auth.Verify(tokens.AccessToken, h.cfg)
			require.NoError(t, err)
			require.Equal(t, http.StatusNoContent,
				status(http.MethodDelete, "/auth/devices/"+claims.SessionID, keeper.AccessToken, nil))
		}},
		{"signed out", login("signed out"), func(tokens usecase.AuthTokens) {
			require.Equal(t, http.StatusNoContent,
				status(http.MethodPost, "/auth/logout", "", fiber.Map{"refreshToken": tokens.RefreshToken}))
		}},
	}
	stolen := login("stolen")
	cases = append(cases, struct {
		name   string
		tokens usecase.AuthTokens
		revoke func(usecase.AuthTokens)
	}{"refresh token reused", refresh(refresh(stolen.RefreshToken).RefreshToken), func(usecase.AuthTokens) {
		require.Equal(t, http.StatusUnauthorized,
			status(http.MethodPost, "/auth/refresh", "", fiber.Map{"refreshToken": stolen.RefreshToken}))
	}})

	keeperStream := call(http.MethodGet, stream, keeper.AccessToken, nil)
	defer keeperStream.Body.Close() //nolint:errcheck
	require.Equal(t, http.StatusOK, keeperStream.StatusCode)

	t.Run("group", func(t *testing.T) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				open := call(http.MethodGet, stream, tc.tokens.AccessToken, nil)
				defer open.Body.Close() //nolint:errcheck
				require.Equal(t, http.StatusOK, open.StatusCode)
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					_, _ = io.Copy(io.Discard, open.Body)
				}()
				require.Equal(t, http.StatusOK, status(http.MethodGet, "/auth/me", tc.tokens.AccessToken, nil))

				tc.revoke(tc.tokens)
				revokedAt := time.Now()

				require.Eventually(t, func() bool {
					return status(http.MethodGet, "/auth/me", tc.tokens.AccessToken, nil) == http.StatusUnauthorized
				}, 7*time.Second, 100*time.Millisecond)
				t.Logf("REST rejected after %s", time.Since(revokedAt).Round(time.Millisecond))
				require.Equal(t, http.StatusUnauthorized, status(http.MethodGet, stream, tc.tokens.AccessToken, nil))

				select {
				case <-ended:
					t.Logf("stream closed after %s", time.Since(revokedAt).Round(time.Millisecond))
				case <-time.After(10*time.Second - time.Since(revokedAt)):
					t.Fatal("stream outlived its revoked session")
				}
			})
		}
	})

	// The user's other device is unaffected, including its open stream.
	require.Equal(t, http.StatusOK, status(http.MethodGet, "/auth/me", keeper.AccessToken, nil))
	line := make([]byte, 6)
	_, err = io.ReadFull(keeperStream.Body, line)
	require.NoError(t, err)
	still := make(chan struct{})
	go func() {
		defer close(still)
		_, _ = io.Copy(io.Discard, keeperStream.Body)
	}()
	select {
	case <-still:
		t.Fatal("the keeper's stream was closed")
	case <-time.After(500 * time.Millisecond):
	}
}

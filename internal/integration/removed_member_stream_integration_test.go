//go:build integration

package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/handler"
	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/route"
	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	"github.com/abdullahPrasetio/relay-api/internal/realtime"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
)

// A member who is removed while their stream is open receives nothing that
// happens afterwards, and is no longer listed as online.
func TestRemovedMemberStopsReceivingEvents(t *testing.T) {
	h := newKeyHarness(t)
	sqlDB, err := h.db.DB()
	require.NoError(t, err)
	notifier := realtime.NewNotifier(sqlDB)
	listener, err := realtime.NewListener(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	ready, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, listener.WaitReady(ready))

	workspaces := usecase.WithChangeNotifier(h.workspaceUC, notifier)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	v1 := app.Group("/api/v1")
	route.RegisterWorkspaceRoutes(v1, handler.NewWorkspaceHandler(workspaces), h.cfg)
	// The default heartbeat (25 s) is longer than this test: only the events
	// themselves can end the stream.
	route.RegisterRealtimeRoutes(v1, handler.NewRealtimeHandler(workspaces, listener, realtime.NewPresenceStore(sqlDB),
		handler.WithPresenceSource(listener), handler.WithPresenceNotifier(notifier)), h.cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.ShutdownWithTimeout(time.Second) })
	base := "http://" + ln.Addr().String() + "/api/v1/workspaces/" + h.workspaceID

	call := func(user uuid.UUID, method, path, body string) *http.Response {
		req, err := http.NewRequest(method, base+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+h.token(t, user))
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	open := func(user uuid.UUID) <-chan string {
		resp := call(user, http.MethodGet, "/stream", "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		lines := make(chan string, 64)
		go func() {
			defer close(lines)
			for scanner := bufio.NewScanner(resp.Body); scanner.Scan(); {
				if scanner.Text() != "" {
					lines <- scanner.Text()
				}
			}
		}()
		require.Equal(t, "retry: 3000", <-lines)
		return lines
	}
	waitFor := func(lines <-chan string, part string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				require.True(t, ok, "stream ended before %q", part)
				if strings.Contains(line, part) {
					return
				}
			case <-deadline:
				t.Fatalf("no %q on the stream", part)
			}
		}
	}
	showPresence := func(entityID string) {
		t.Helper()
		resp := call(h.owner, http.MethodPost, "/presence", `{"entityId":"`+entityID+`"}`)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}
	push := func(id string) {
		t.Helper()
		_, _, err := workspaces.PushChanges(context.Background(), h.workspaceID, h.owner, []entity.Change{{
			OpID: uuid.NewString(), ID: id, Kind: entity.KindCollection, Payload: json.RawMessage(`{"name":"API"}`),
		}})
		require.NoError(t, err)
	}
	online := func() string {
		resp := call(h.owner, http.MethodGet, "/presence", "")
		var body struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
		return string(body.Data)
	}

	viewer, editor, keeper := open(h.viewer), open(h.editor), open(h.admin)
	showPresence("req_before")
	for _, lines := range []<-chan string{viewer, editor, keeper} {
		waitFor(lines, "req_before")
	}
	require.Equal(t, http.StatusOK, call(h.editor, http.MethodPost, "/presence", `{"entityId":"req_before"}`).StatusCode)
	for _, lines := range []<-chan string{viewer, editor, keeper} {
		waitFor(lines, h.editor.String())
	}
	require.Contains(t, online(), h.editor.String())

	for _, removed := range []uuid.UUID{h.viewer, h.editor} {
		resp := call(h.owner, http.MethodDelete, "/members/"+removed.String(), "")
		require.Equal(t, http.StatusNoContent, resp.StatusCode)
	}
	require.NotContains(t, online(), h.editor.String())

	requireEnded := func(lines <-chan string) {
		t.Helper()
		select {
		case line, ok := <-lines:
			require.False(t, ok, "removed member received %q", line)
		case <-time.After(5 * time.Second):
			t.Fatal("the removed member's stream stayed open")
		}
	}
	// The first event after the removal ends both streams.
	showPresence("req_after")
	waitFor(keeper, "req_after")
	requireEnded(viewer)
	requireEnded(editor)

	push("col_after")
	waitFor(keeper, `"seq":`)
	require.Equal(t, http.StatusNotFound, call(h.viewer, http.MethodGet, "/stream", "").StatusCode)
}

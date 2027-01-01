package handler_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/handler"
	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	"github.com/abdullahPrasetio/relay-api/internal/realtime"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
)

// openMemberStream opens a stream for a member whose later membership lookups
// return whatever the test stores in lookupErr.
func openMemberStream(t *testing.T, heartbeat time.Duration) (
	source *realtimeFakeSource, presence *fakePresenceSource, lookupErr *atomic.Pointer[error], lines <-chan string,
) {
	t.Helper()
	member := uuid.New()
	source = newRealtimeFakeSource()
	presence = &fakePresenceSource{subs: make(map[string]chan realtime.PresenceEvent)}
	lookupErr = &atomic.Pointer[error]{}
	workspaces := &realtimeStubWorkspaceUC{
		getWorkspace: func(_ context.Context, _ uuid.UUID, id string) (*entity.WorkspaceWithRole, error) {
			if err := lookupErr.Load(); err != nil {
				return nil, *err
			}
			return &entity.WorkspaceWithRole{Workspace: entity.Workspace{ID: id}, Role: entity.RoleViewer}, nil
		},
	}
	h := handler.NewRealtimeHandler(workspaces, source, &realtimeFakePresence{},
		handler.WithPresenceSource(presence), handler.WithHeartbeatInterval(heartbeat))
	cfg := realtimeAuthConfig()
	client, cleanup := startRealtimeServer(t, newRealtimeTestApp(h, cfg))
	t.Cleanup(cleanup)

	resp, err := client.Do(realtimeStreamRequest(t, cfg, member))
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "text/event-stream", resp.Header.Get(fiber.HeaderContentType))
	lines = realtimeLines(resp.Body)
	require.True(t, waitForLine(t, lines, func(s string) bool { return s == "retry: 3000" }, 3*time.Second))
	return source, presence, lookupErr, lines
}

// requireStreamEnds fails when the stream stays open or sends anything but
// heartbeats first.
func requireStreamEnds(t *testing.T, lines <-chan string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				return
			}
			require.True(t, strings.HasPrefix(line, ":"), "removed member received %q", line)
		case <-deadline:
			t.Fatal("the stream stayed open")
		}
	}
}

func TestStreamEndsInsteadOfSendingEventsToRemovedMember(t *testing.T) {
	entityID := "req_secret"
	for name, publish := range map[string]func(*realtimeFakeSource, *fakePresenceSource){
		"change": func(source *realtimeFakeSource, _ *fakePresenceSource) { source.seqs <- 7 },
		"presence": func(_ *realtimeFakeSource, presence *fakePresenceSource) {
			presence.publish(realtime.PresenceEvent{WorkspaceID: "ws_1", UserID: uuid.New(), EntityID: &entityID})
		},
	} {
		t.Run(name, func(t *testing.T) {
			source, presence, lookupErr, lines := openMemberStream(t, time.Hour)
			lookupErr.Store(&usecase.ErrNotFound)
			publish(source, presence)
			requireStreamEnds(t, lines)
		})
	}
}

func TestHeartbeatSurvivesMembershipLookupError(t *testing.T) {
	_, _, lookupErr, lines := openMemberStream(t, 30*time.Millisecond)
	isHeartbeat := func(s string) bool { return s == ": heartbeat" }

	unavailable := errors.New("database unavailable")
	lookupErr.Store(&unavailable)
	time.Sleep(60 * time.Millisecond)
	for range 3 {
		require.True(t, waitForLine(t, lines, isHeartbeat, 3*time.Second), "a database error closed a quiet stream")
	}
}

func TestHeartbeatEndsQuietStreamAfterRemoval(t *testing.T) {
	_, _, lookupErr, lines := openMemberStream(t, 30*time.Millisecond)
	lookupErr.Store(&usecase.ErrNotFound)
	requireStreamEnds(t, lines)
}

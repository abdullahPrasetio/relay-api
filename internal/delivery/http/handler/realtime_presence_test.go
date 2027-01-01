package handler_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/handler"
	"github.com/abdullahPrasetio/relay-api/internal/realtime"
)

type fakePresenceNotifier struct {
	mu     sync.Mutex
	events []realtime.Presence
}

func (n *fakePresenceNotifier) NotifyPresence(_ context.Context, p realtime.Presence) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.events = append(n.events, p)
	return nil
}

type fakePresenceSource struct {
	mu   sync.Mutex
	subs map[string]chan realtime.PresenceEvent
}

func (s *fakePresenceSource) ListenPresence(ctx context.Context, workspaceID string) (<-chan realtime.PresenceEvent, error) {
	ch := make(chan realtime.PresenceEvent, 4)
	s.mu.Lock()
	s.subs[workspaceID] = ch
	s.mu.Unlock()
	go func() {
		<-ctx.Done()
		s.mu.Lock()
		delete(s.subs, workspaceID)
		s.mu.Unlock()
		close(ch)
	}()
	return ch, nil
}

func (s *fakePresenceSource) publish(ev realtime.PresenceEvent) {
	s.mu.Lock()
	ch := s.subs[ev.WorkspaceID]
	s.mu.Unlock()
	if ch != nil {
		ch <- ev
	}
}

func TestPostPresenceNotifiesAndStreamForwardsPresence(t *testing.T) {
	member := uuid.MustParse("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	source := newRealtimeFakeSource()
	presenceSrc := &fakePresenceSource{subs: make(map[string]chan realtime.PresenceEvent)}
	notifier := &fakePresenceNotifier{}
	store := &realtimeFakePresence{}
	h := handler.NewRealtimeHandler(
		memberWorkspaces(member),
		source,
		store,
		handler.WithPresenceSource(presenceSrc),
		handler.WithPresenceNotifier(notifier),
	)
	cfg := realtimeAuthConfig()
	app := newRealtimeTestApp(h, cfg)

	client, cleanup := startRealtimeServer(t, app)
	defer cleanup()

	resp, err := client.Do(realtimeStreamRequest(t, cfg, member))
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck
	require.Equal(t, fiber.StatusOK, resp.StatusCode)

	lines := realtimeLines(resp.Body)
	require.True(t, waitForLine(t, lines, func(s string) bool { return s == "retry: 3000" }, 3*time.Second))

	entity := "req_42"
	presenceSrc.publish(realtime.PresenceEvent{
		WorkspaceID: "ws_1",
		UserID:      member,
		EntityID:    &entity,
		LastSeen:    time.Now().UTC(),
	})

	require.True(t, waitForLine(t, lines, func(s string) bool { return s == "event: presence" }, 3*time.Second))
	require.True(t, waitForLine(t, lines, func(s string) bool { return strings.Contains(s, `"entityId":"req_42"`) }, 3*time.Second))

	postReq := httptestNewRequest(
		http.MethodPost,
		"/api/v1/workspaces/ws_1/presence",
		`{"entityId":"req_42"}`,
		realtimeToken(t, cfg, member),
	)
	postResp, err := app.Test(postReq, -1)
	require.NoError(t, err)
	defer postResp.Body.Close() //nolint:errcheck
	require.Equal(t, fiber.StatusOK, postResp.StatusCode)

	notifier.mu.Lock()
	defer notifier.mu.Unlock()
	require.Len(t, notifier.events, 1)
	require.Equal(t, "ws_1", notifier.events[0].WorkspaceID)
	require.Equal(t, member, notifier.events[0].UserID)
	require.NotNil(t, notifier.events[0].EntityID)
	require.Equal(t, "req_42", *notifier.events[0].EntityID)
}

package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
)

// hitRecorder answers every mock request and holds each log write until
// release is closed, which is what a slow insert looks like to the handler.
type hitRecorder struct {
	usecase.MockUseCase

	release chan struct{}
	err     error
	mu      sync.Mutex
	hits    []string
}

func (r *hitRecorder) Resolve(context.Context, string, entity.MockRequest) (*entity.MockResponse, error) {
	return &entity.MockResponse{Matched: true, EndpointID: uuid.New(), StatusCode: fiber.StatusOK}, nil
}

func (r *hitRecorder) RecordHit(_ context.Context, hit *entity.MockRequestLog) error {
	<-r.release
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hits = append(r.hits, hitKey(hit.WorkspaceID, hit.Method, hit.Path))
	return r.err
}

func hitKey(workspaceID, method, path string) string {
	return fmt.Sprintf("%s %s %s", workspaceID, method, path)
}

// serveMocks runs the public route on a real listener: app.Test opens a new
// connection per call, so it never reuses the request buffers.
func serveMocks(t *testing.T, handler *MockHandler) string {
	t.Helper()
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.All("/mock/:workspaceId/*", handler.Serve)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- app.Listener(listener) }()
	t.Cleanup(func() {
		require.NoError(t, app.ShutdownWithTimeout(5*time.Second))
		require.NoError(t, <-done)
	})
	return "http://" + listener.Addr().String()
}

// TestServeRecordsHitsUnderTheirOwnWorkspace guards against the async log
// reading strings that Fiber has already reused for a later request, which
// filed hits under another workspace.
func TestServeRecordsHitsUnderTheirOwnWorkspace(t *testing.T) {
	const workers, perWorker = 16, 12

	recorder := &hitRecorder{release: make(chan struct{})}
	handler := NewMockHandler(recorder)
	base := serveMocks(t, handler)

	want := make([]string, 0, workers*perWorker)
	for worker := range workers {
		for i := range perWorker {
			workspaceID, method, path := hitFixture(worker, i)
			want = append(want, hitKey(workspaceID, method, path))
		}
	}

	errs := make(chan error, workers)
	for worker := range workers {
		go func() {
			client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}
			defer client.CloseIdleConnections()
			for i := range perWorker {
				workspaceID, method, path := hitFixture(worker, i)
				if err := callMock(client, method, base+"/mock/"+workspaceID+path); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range workers {
		require.NoError(t, <-errs)
	}
	close(recorder.release)
	handler.hits.Wait()

	require.ElementsMatch(t, want, recorder.hits)
}

// hitFixture alternates workspace and method on each connection and gives
// every request a unique path of equal length.
func hitFixture(worker, i int) (workspaceID, method, path string) {
	if (worker+i)%2 == 0 {
		return "ws_a", http.MethodPut, fmt.Sprintf("/aaaa/%02d/%02d", worker, i)
	}
	return "ws_b", http.MethodGet, fmt.Sprintf("/bbbb/%02d/%02d", worker, i)
}

func callMock(client *http.Client, method, url string) error {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: status %d", method, url, res.StatusCode)
	}
	return nil
}

// TestServeLogsFailedHitWrites: the caller still gets the mock, but a hit that
// could not be stored must leave a trace for the operator.
func TestServeLogsFailedHitWrites(t *testing.T) {
	var out bytes.Buffer
	previous := log.Logger
	log.Logger = zerolog.New(zerolog.SyncWriter(&out))

	recorder := &hitRecorder{release: make(chan struct{}), err: errors.New("insert failed")}
	close(recorder.release)
	handler := NewMockHandler(recorder)
	app := fiber.New()
	app.All("/mock/:workspaceId/*", handler.Serve)

	req, err := http.NewRequest(http.MethodGet, "/mock/ws_a/orders", nil)
	require.NoError(t, err)
	res, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, fiber.StatusOK, res.StatusCode)

	handler.hits.Wait()
	log.Logger = previous
	require.Contains(t, out.String(), "insert failed")
	require.Contains(t, out.String(), "ws_a")
	require.NotContains(t, out.String(), "/orders", "request paths stay out of the operator log")
}

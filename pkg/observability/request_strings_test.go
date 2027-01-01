package observability

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

// These tests guard against keeping strings read from *fiber.Ctx after the
// handler returns: they point into buffers Fiber reuses for the next request.

var testMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
}

const (
	testWorkers   = 8
	testPerWorker = 20
)

// hammer calls path concurrently, cycling through testMethods on keep-alive
// connections. It needs a real listener because app.Test never reuses buffers.
func hammer(t *testing.T, app *fiber.App, path string, decorate func(req *http.Request, worker, i int)) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- app.Listener(listener) }()
	t.Cleanup(func() {
		require.NoError(t, app.ShutdownWithTimeout(5*time.Second))
		require.NoError(t, <-done)
	})

	url := "http://" + listener.Addr().String() + path
	errs := make(chan error, testWorkers)
	for worker := range testWorkers {
		go func() {
			client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}
			defer client.CloseIdleConnections()
			errs <- func() error {
				for i := range testPerWorker {
					req, err := http.NewRequest(testMethods[i%len(testMethods)], url, nil)
					if err != nil {
						return err
					}
					if decorate != nil {
						decorate(req, worker, i)
					}
					resp, err := client.Do(req)
					if err != nil {
						return err
					}
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return fmt.Errorf("%s: status %d", req.Method, resp.StatusCode)
					}
				}
				return nil
			}()
		}()
	}
	for range testWorkers {
		require.NoError(t, <-errs)
	}
}

func ok(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) }

func TestMetricsKeepMethodLabelsAcrossConcurrentRequests(t *testing.T) {
	const path = "/metrics-label-test"
	httpRequestsTotal.Reset() // the registry is global, so -count=N would add up
	httpRequestDuration.Reset()
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Get("/metrics", MetricsHandler())
	app.Use(MetricsMiddleware())
	app.All(path, ok)

	hammer(t, app, path, nil)

	// A corrupted label makes two series collide, which fails the scrape.
	resp, err := app.Test(mustRequest(t, "/metrics"), -1)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, fiber.StatusOK, resp.StatusCode, string(body))

	families, err := registry.Gather()
	require.NoError(t, err)
	got := map[string]int{}
	for _, family := range families {
		if family.GetName() != "wapgo_http_requests_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, pair := range metric.GetLabel() {
				labels[pair.GetName()] = pair.GetValue()
			}
			if labels["route"] == path {
				got[labels["method"]] += int(metric.GetCounter().GetValue())
			}
		}
	}
	want := map[string]int{}
	for _, method := range testMethods {
		want[method] = testWorkers * testPerWorker / len(testMethods)
	}
	require.Equal(t, want, got)
}

func mustRequest(t *testing.T, path string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, path, nil)
	require.NoError(t, err)
	return req
}

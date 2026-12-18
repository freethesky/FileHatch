package observability

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func mustNew(t *testing.T, cfg Config) *Observer {
	t.Helper()
	o, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func scrape(t *testing.T, o *Observer, auth string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	o.Metrics().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met before deadline")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Mirrors main.go: middleware registered before routes, routes frozen afterwards.
func newEcho(t *testing.T, o *Observer) *echo.Echo {
	e := echo.New()
	e.Use(o.Middleware)
	e.Use(middleware.Recover())
	e.GET("/api/files/:id", func(c echo.Context) error { return c.String(http.StatusOK, "ok") })
	e.GET("/api/fail", func(c echo.Context) error { return echo.NewHTTPError(http.StatusInternalServerError, "boom") })
	e.GET("/api/forbidden", func(c echo.Context) error { return echo.NewHTTPError(http.StatusForbidden) })
	e.GET("/api/panic", func(c echo.Context) error { panic("kaboom") })
	e.GET("/api/health", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	o.SetRoutes(e.Routes())
	return e
}

func serve(e http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestMiddlewareMetricsAndAllowlist(t *testing.T) {
	o := mustNew(t, Config{Version: "0.18.0"})
	e := newEcho(t, o)

	rec := serve(e, http.MethodGet, "/api/files/secret-doc?token=supersecret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if id := rec.Header().Get(echo.HeaderXRequestID); !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Fatalf("bad X-Request-Id %q", id)
	}
	if serve(e, http.MethodGet, "/api/fail").Code != 500 ||
		serve(e, http.MethodGet, "/api/forbidden").Code != 403 ||
		serve(e, http.MethodGet, "/api/panic").Code != 500 ||
		serve(e, http.MethodGet, "/api/private/alice/payroll.xlsx").Code != 404 {
		t.Fatal("unexpected status codes")
	}

	code, body := scrape(t, o, "")
	if code != http.StatusOK {
		t.Fatalf("metrics status %d", code)
	}
	for _, want := range []string{
		`filehatch_http_request_duration_seconds_count{route="/api/files/:id"} 1`,
		`filehatch_http_request_duration_seconds_bucket{route="/api/files/:id",le="+Inf"} 1`,
		`filehatch_http_request_errors_total{route="/api/files/:id",class="4xx"} 0`,
		`filehatch_http_request_errors_total{route="/api/fail",class="5xx"} 1`,
		`filehatch_http_request_errors_total{route="/api/forbidden",class="4xx"} 1`,
		`filehatch_http_request_errors_total{route="/api/panic",class="5xx"} 1`,
		`filehatch_http_request_errors_total{route="unmatched",class="4xx"} 1`,
		`filehatch_request_events_dropped_total 0`,
		`filehatch_build_info{version="0.18.0"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"secret-doc", "supersecret", "alice", "payroll"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("metrics leaked %q", forbidden)
		}
	}
	rec = httptest.NewRecorder()
	o.Metrics().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/metrics", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /metrics: %d", rec.Code)
	}
}

func TestRoutesBeforeSetRoutesAreUnmatched(t *testing.T) {
	o := mustNew(t, Config{})
	e := echo.New()
	e.Use(o.Middleware)
	e.GET("/api/users/:name", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	serve(e, http.MethodGet, "/api/users/bob")
	_, body := scrape(t, o, "")
	if !strings.Contains(body, `route="unmatched"`) || strings.Contains(body, "/api/users") {
		t.Fatalf("expected unmatched before SetRoutes:\n%s", body)
	}
}

func TestWrapHandlerFixedLabel(t *testing.T) {
	o := mustNew(t, Config{})
	h := o.WrapHandler("/webdav", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
	}))
	rec := serve(h, "PROPFIND", "/webdav/alice/secret.txt")
	if rec.Code != http.StatusMultiStatus || rec.Header().Get(echo.HeaderXRequestID) == "" {
		t.Fatalf("unexpected response %d", rec.Code)
	}
	_, body := scrape(t, o, "")
	if !strings.Contains(body, `filehatch_http_request_duration_seconds_count{route="/webdav"} 1`) || strings.Contains(body, "alice") {
		t.Fatalf("unexpected metrics:\n%s", body)
	}
}

func TestMetricsToken(t *testing.T) {
	o := mustNew(t, Config{MetricsToken: "s3cret"})
	if code, _ := scrape(t, o, ""); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", code)
	}
	if code, _ := scrape(t, o, "Bearer wrong"); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", code)
	}
	if code, _ := scrape(t, o, "Bearer s3cret"); code != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", code)
	}
}

func TestServeMetricsSeparateListener(t *testing.T) {
	o := mustNew(t, Config{MetricsAddr: "127.0.0.1:0"})
	// Bind a free port first to learn an address, then reuse it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	o.cfg.MetricsAddr = addr
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := o.ServeMetrics(ctx); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://" + addr + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "filehatch_request_events_dropped_total") {
		t.Fatalf("bad scrape %d %s", resp.StatusCode, body)
	}
	resp, err = http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("metrics listener must not serve API routes, got %d", resp.StatusCode)
	}
	if err := mustNew(t, Config{MetricsAddr: addr}).ServeMetrics(ctx); err == nil {
		t.Fatal("expected listen error on busy address")
	}
	if err := mustNew(t, Config{}).ServeMetrics(ctx); err != nil {
		t.Fatalf("empty address must be a no-op: %v", err)
	}
}

func TestConfigValidation(t *testing.T) {
	for _, bad := range []string{"ftp://logstash:8080", "http://user:pw@logstash:8080", "http://logstash:8080/?k=v", "logstash:8080", "http://"} {
		if _, err := New(Config{EventURL: bad}); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
	t.Setenv("FH_METRICS_ADDR", " api-metrics:9108 ")
	t.Setenv("FH_REQUEST_EVENT_URL", "http://logstash:8080")
	t.Setenv("FH_REQUEST_EVENT_QUEUE", "64")
	cfg := ConfigFromEnv()
	if cfg.MetricsAddr != "api-metrics:9108" || cfg.EventURL != "http://logstash:8080" || cfg.QueueSize != 64 {
		t.Fatalf("unexpected config %+v", cfg)
	}
}

func TestCollectors(t *testing.T) {
	o := mustNew(t, Config{Collectors: []Collector{
		FileVersionCollector(func() FileVersionStats {
			return FileVersionStats{Enabled: true, StoredBytes: 123456, PruneFailuresTotal: 3, SnapshotsTotal: 7}
		}),
		{Name: "broken", Collect: func(context.Context) ([]Sample, error) { return nil, errors.New("db unavailable") }},
		{Name: "panics", Collect: func(context.Context) ([]Sample, error) { panic("x") }},
		{Name: "badname", Collect: func(context.Context) ([]Sample, error) {
			return []Sample{{Name: `evil{path="/alice"}`, Value: 1}}, nil
		}},
		{Name: "slow", Collect: func(ctx context.Context) ([]Sample, error) { <-ctx.Done(); return nil, ctx.Err() }},
	}})
	start := time.Now()
	_, body := scrape(t, o, "")
	if time.Since(start) > 5*time.Second {
		t.Fatal("slow collector not bounded")
	}
	for _, want := range []string{
		"filehatch_file_versions_enabled 1",
		"filehatch_file_versions_stored_bytes 123456",
		"filehatch_file_versions_prune_failures_total 3",
		"filehatch_file_versions_snapshots_total 7",
		`filehatch_collector_success{collector="file_versions"} 1`,
		`filehatch_collector_success{collector="broken"} 0`,
		`filehatch_collector_success{collector="panics"} 0`,
		`filehatch_collector_success{collector="slow"} 0`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q\n%s", want, body)
		}
	}
	if strings.Contains(body, "alice") {
		t.Error("invalid sample name was exported")
	}
}

func TestEventShippingPrivacyAndBatching(t *testing.T) {
	var (
		mu       sync.Mutex
		events   []map[string]any
		rawBodys []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var batch []map[string]any
		if err := json.Unmarshal(b, &batch); err != nil {
			t.Errorf("batch is not a JSON array: %s", b)
		}
		mu.Lock()
		rawBodys = append(rawBodys, string(b))
		events = append(events, batch...)
		mu.Unlock()
	}))
	defer srv.Close()

	o := mustNew(t, Config{EventURL: srv.URL})
	e := newEcho(t, o)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o.StartShipping(ctx)
	o.StartShipping(ctx) // idempotent

	req := httptest.NewRequest("BREW", "/secret/user/alice?token=mysecret&password=123", strings.NewReader(`{"secret":"payload"}`))
	req.Header.Set("Authorization", "Bearer top-secret-jwt")
	req.Header.Set("Cookie", "session=private-cookie")
	req.RemoteAddr = "203.0.113.9:5555"
	e.ServeHTTP(httptest.NewRecorder(), req)
	serve(e, http.MethodGet, "/api/files/bob-taxes.pdf")

	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(events) == 2 })
	waitFor(t, func() bool { return o.shipped.Load() == 2 })
	mu.Lock()
	defer mu.Unlock()
	allowed := map[string]bool{"request_id": true, "route": true, "method": true, "status": true, "duration_ms": true, "@timestamp": true}
	for _, ev := range events {
		if len(ev) != len(allowed) {
			t.Errorf("unexpected keys %v", ev)
		}
		for k := range ev {
			if !allowed[k] {
				t.Errorf("disallowed key %q", k)
			}
		}
	}
	if events[0]["route"] != UnmatchedRoute || events[0]["method"] != "OTHER" {
		t.Errorf("unexpected first event %v", events[0])
	}
	if events[1]["route"] != "/api/files/:id" || events[1]["method"] != "GET" {
		t.Errorf("unexpected second event %v", events[1])
	}
	raw := strings.Join(rawBodys, "\n")
	for _, forbidden := range []string{"alice", "mysecret", "top-secret-jwt", "private-cookie", "payload", "203.0.113.9", "bob-taxes"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("event leaked %q: %s", forbidden, raw)
		}
	}
}

func TestEventShippingOutage(t *testing.T) {
	t.Run("non-2xx counts as dropped", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()
		o := mustNew(t, Config{EventURL: srv.URL})
		e := newEcho(t, o)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		o.StartShipping(ctx)
		if serve(e, http.MethodGet, "/api/health").Code != http.StatusOK {
			t.Fatal("request failed during outage")
		}
		waitFor(t, func() bool { return o.dropped.Load() >= 1 })
	})

	t.Run("unreachable backend never blocks requests", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		closed := srv.URL
		srv.Close()
		o := mustNew(t, Config{EventURL: closed})
		e := newEcho(t, o)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		o.StartShipping(ctx)
		start := time.Now()
		if serve(e, http.MethodGet, "/api/health").Code != http.StatusOK {
			t.Fatal("request failed during outage")
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Fatalf("middleware blocked %v", d)
		}
		waitFor(t, func() bool { return o.dropped.Load() >= 1 })
		_, body := scrape(t, o, "")
		if !strings.Contains(body, "filehatch_request_events_dropped_total 1") {
			t.Errorf("drop not exported:\n%s", body)
		}
	})

	t.Run("hung backend and full queue drop without blocking", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()
		defer close(release)
		o := mustNew(t, Config{EventURL: srv.URL, QueueSize: 8, BatchSize: 2})
		e := newEcho(t, o)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		o.StartShipping(ctx)
		start := time.Now()
		for i := 0; i < 300; i++ {
			if serve(e, http.MethodGet, "/api/health").Code != http.StatusOK {
				t.Fatalf("request %d failed", i)
			}
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("requests blocked under backpressure: %v", d)
		}
		if o.dropped.Load() < 280 {
			t.Fatalf("expected most events dropped, got %d", o.dropped.Load())
		}
		if q := len(o.events); q > 8 {
			t.Fatalf("queue exceeded bound: %d", q)
		}
	})

	t.Run("shipping disabled records metrics only", func(t *testing.T) {
		o := mustNew(t, Config{})
		e := newEcho(t, o)
		o.StartShipping(context.Background())
		serve(e, http.MethodGet, "/api/health")
		if o.events != nil || o.dropped.Load() != 0 {
			t.Fatal("unexpected event queue when disabled")
		}
	})
}

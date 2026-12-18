// Package observability records bounded request metrics, serves them on an
// internal Prometheus listener and ships sanitized request events.
//
// Privacy contract: metric labels and shipped events only ever contain the
// registered Echo route template (or a fixed label), an allowlisted HTTP
// method, the status code, the latency and a server-generated request ID.
// Raw URLs, query strings, headers, bodies, user names and client addresses
// are never recorded.
package observability

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
)

// UnmatchedRoute labels requests that did not match an allowlisted route.
const UnmatchedRoute = "unmatched"

// ContextKeyRequestID is the echo.Context key holding the generated request ID.
const ContextKeyRequestID = "request_id"

// bucket upper bounds in seconds.
var buckets = [...]float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Sample is one gauge or counter value produced by a Collector.
// Name must be a valid Prometheus metric name; samples carry no labels so
// collectors cannot introduce user or path cardinality.
type Sample struct {
	Name  string
	Help  string
	Type  string // "gauge" or "counter"
	Value float64
}

// Collector returns point-in-time samples. It is called on every scrape with a
// bounded context; an error marks the collector as failed for that scrape.
type Collector struct {
	Name    string
	Collect func(ctx context.Context) ([]Sample, error)
}

// Config controls an Observer. The zero value records metrics only.
type Config struct {
	// MetricsAddr is the internal listen address for /metrics, e.g. "api-metrics:9108".
	// Empty disables the listener. Never expose it through the public API port.
	MetricsAddr string
	// MetricsToken, when set, requires "Authorization: Bearer <token>" on /metrics.
	MetricsToken string
	// EventURL is the HTTP(S) endpoint (Logstash http input) for request events.
	// Empty disables shipping.
	EventURL string
	// QueueSize bounds buffered events; when full, events are dropped. Default 1024.
	QueueSize int
	// BatchSize is the maximum events per POST. Default 100.
	BatchSize int
	// Version is exported as filehatch_build_info{version}.
	Version string
	// Collectors add process-level gauges and counters (e.g. file versions).
	Collectors []Collector
}

// ConfigFromEnv reads FH_METRICS_ADDR, FH_METRICS_TOKEN, FH_REQUEST_EVENT_URL,
// FH_REQUEST_EVENT_QUEUE and FH_REQUEST_EVENT_BATCH.
func ConfigFromEnv() Config {
	cfg := Config{
		MetricsAddr:  strings.TrimSpace(os.Getenv("FH_METRICS_ADDR")),
		MetricsToken: os.Getenv("FH_METRICS_TOKEN"),
		EventURL:     strings.TrimSpace(os.Getenv("FH_REQUEST_EVENT_URL")),
	}
	cfg.QueueSize, _ = strconv.Atoi(os.Getenv("FH_REQUEST_EVENT_QUEUE"))
	cfg.BatchSize, _ = strconv.Atoi(os.Getenv("FH_REQUEST_EVENT_BATCH"))
	return cfg
}

type series struct {
	count   uint64
	err4xx  uint64
	err5xx  uint64
	elapsed float64
	buckets [len(buckets)]uint64
}

type event struct {
	ID       string    `json:"request_id"`
	Route    string    `json:"route"`
	Method   string    `json:"method"`
	Status   int       `json:"status"`
	Duration float64   `json:"duration_ms"`
	Time     time.Time `json:"@timestamp"`
}

// Observer is safe for concurrent use.
type Observer struct {
	cfg       Config
	routes    atomic.Pointer[map[string]struct{}]
	mu        sync.Mutex
	series    map[string]*series
	events    chan event
	endpoint  string
	started   atomic.Bool
	dropped   atomic.Uint64
	shipped   atomic.Uint64
	collected sync.Mutex // serializes collector runs
}

// New validates cfg and builds an Observer. Register Middleware first, then
// call SetRoutes(e.Routes()) after every route is registered.
func New(cfg Config) (*Observer, error) {
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 1024
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 100
	}
	o := &Observer{cfg: cfg, series: make(map[string]*series)}
	if cfg.EventURL != "" {
		u, err := url.Parse(cfg.EventURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("observability: FH_REQUEST_EVENT_URL must be an http(s) URL without credentials, query or fragment")
		}
		o.endpoint = u.String()
		o.events = make(chan event, cfg.QueueSize)
	}
	empty := map[string]struct{}{}
	o.routes.Store(&empty)
	return o, nil
}

// SetRoutes replaces the route allowlist. Only these templates become labels.
func (o *Observer) SetRoutes(routes []*echo.Route) {
	m := make(map[string]struct{}, len(routes))
	for _, r := range routes {
		if r != nil && r.Path != "" {
			m[r.Path] = struct{}{}
		}
	}
	o.routes.Store(&m)
}

func (o *Observer) label(path string) string {
	if _, ok := (*o.routes.Load())[path]; ok {
		return path
	}
	return UnmatchedRoute
}

func safeMethod(method string) string {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PROPFIND", "PROPPATCH", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK":
		return method
	}
	return "OTHER"
}

func newRequestID() string {
	var id [16]byte
	_, _ = rand.Read(id[:]) // crypto/rand never fails on supported platforms (Go 1.24+)
	return hex.EncodeToString(id[:])
}

// Middleware must be the outermost e.Use middleware (before Recover) so that
// rate-limited, panicking and failing requests are all measured. It handles
// the handler error itself via c.Error and returns nil.
func (o *Observer) Middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		requestID := newRequestID()
		c.Set(ContextKeyRequestID, requestID)
		c.Response().Header().Set(echo.HeaderXRequestID, requestID)
		start := time.Now()
		if err := next(c); err != nil {
			c.Error(err)
		}
		o.record(requestID, o.label(c.Path()), c.Request().Method, c.Response().Status, start)
		return nil
	}
}

// WrapHandler measures a non-Echo handler (e.g. WebDAV) under a fixed route label.
func (o *Observer) WrapHandler(route string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := newRequestID()
		w.Header().Set(echo.HeaderXRequestID, requestID)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		defer func() {
			o.record(requestID, route, r.Method, sw.status, start)
		}()
		h.ServeHTTP(sw, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status, w.wroteHeader = code, true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (o *Observer) record(requestID, route, method string, status int, start time.Time) {
	elapsed := time.Since(start).Seconds()
	o.mu.Lock()
	s := o.series[route]
	if s == nil {
		s = &series{}
		o.series[route] = s
	}
	s.count++
	switch {
	case status >= 500:
		s.err5xx++
	case status >= 400:
		s.err4xx++
	}
	s.elapsed += elapsed
	for i, b := range buckets {
		if elapsed <= b {
			s.buckets[i]++
		}
	}
	o.mu.Unlock()
	if o.events == nil {
		return
	}
	select {
	case o.events <- event{requestID, route, safeMethod(method), status, elapsed * 1000, start.UTC()}:
	default:
		o.dropped.Add(1)
	}
}

// StartShipping starts the single event consumer. It never blocks requests:
// a full queue, a failed POST or a non-2xx reply increments the drop counter.
// Cancel ctx during shutdown. It is a no-op when EventURL is empty.
func (o *Observer) StartShipping(ctx context.Context) {
	if o.events == nil || !o.started.CompareAndSwap(false, true) {
		return
	}
	client := &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	go func() {
		defer client.CloseIdleConnections()
		batch := make([]event, 0, o.cfg.BatchSize)
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-o.events:
				batch = append(batch[:0], e)
			drain:
				for len(batch) < o.cfg.BatchSize {
					select {
					case e := <-o.events:
						batch = append(batch, e)
					default:
						break drain
					}
				}
				if o.post(ctx, client, batch) {
					o.shipped.Add(uint64(len(batch)))
				} else {
					o.dropped.Add(uint64(len(batch)))
				}
			}
		}
	}()
}

func (o *Observer) post(ctx context.Context, client *http.Client, batch []event) bool {
	data, err := json.Marshal(batch)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	return resp.StatusCode/100 == 2
}

// ServeMetrics listens on cfg.MetricsAddr and serves /metrics until ctx ends.
// It returns the listen error synchronously; it is a no-op when the address is empty.
func (o *Observer) ServeMetrics(ctx context.Context) error {
	if o.cfg.MetricsAddr == "" {
		return nil
	}
	ln, err := net.Listen("tcp", o.cfg.MetricsAddr)
	if err != nil {
		return fmt.Errorf("observability: metrics listener: %w", err)
	}
	srv := &http.Server{Handler: o.Metrics(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// Metrics returns the Prometheus text handler for the internal listener only.
func (o *Observer) Metrics() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		if o.cfg.MetricsToken != "" {
			want := "Bearer " + o.cfg.MetricsToken
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(want)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		var buf bytes.Buffer
		o.write(r.Context(), &buf)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(buf.Bytes())
	})
	return mux
}

func (o *Observer) write(ctx context.Context, w *bytes.Buffer) {
	o.mu.Lock()
	keys := make([]string, 0, len(o.series))
	snap := make(map[string]series, len(o.series))
	for k, s := range o.series {
		keys = append(keys, k)
		snap[k] = *s
	}
	o.mu.Unlock()
	sort.Strings(keys)

	fmt.Fprintln(w, "# HELP filehatch_http_request_duration_seconds API request latency by route template.")
	fmt.Fprintln(w, "# TYPE filehatch_http_request_duration_seconds histogram")
	for _, route := range keys {
		s := snap[route]
		for i, b := range buckets {
			fmt.Fprintf(w, "filehatch_http_request_duration_seconds_bucket{route=%q,le=%q} %d\n", route, strconv.FormatFloat(b, 'g', -1, 64), s.buckets[i])
		}
		fmt.Fprintf(w, "filehatch_http_request_duration_seconds_bucket{route=%q,le=\"+Inf\"} %d\n", route, s.count)
		fmt.Fprintf(w, "filehatch_http_request_duration_seconds_sum{route=%q} %g\n", route, s.elapsed)
		fmt.Fprintf(w, "filehatch_http_request_duration_seconds_count{route=%q} %d\n", route, s.count)
	}
	fmt.Fprintln(w, "# HELP filehatch_http_request_errors_total API responses with status >= 400 by route template and class.")
	fmt.Fprintln(w, "# TYPE filehatch_http_request_errors_total counter")
	for _, route := range keys {
		s := snap[route]
		fmt.Fprintf(w, "filehatch_http_request_errors_total{route=%q,class=\"4xx\"} %d\n", route, s.err4xx)
		fmt.Fprintf(w, "filehatch_http_request_errors_total{route=%q,class=\"5xx\"} %d\n", route, s.err5xx)
	}
	writeSample(w, "filehatch_request_events_dropped_total", "Request events dropped (queue full or delivery failure).", "counter", float64(o.dropped.Load()))
	writeSample(w, "filehatch_request_events_shipped_total", "Request events delivered to the log pipeline.", "counter", float64(o.shipped.Load()))
	queued := 0
	if o.events != nil {
		queued = len(o.events)
	}
	writeSample(w, "filehatch_request_events_queued", "Request events waiting for delivery.", "gauge", float64(queued))
	if o.cfg.Version != "" {
		fmt.Fprintf(w, "# HELP filehatch_build_info Build information.\n# TYPE filehatch_build_info gauge\nfilehatch_build_info{version=%q} 1\n", o.cfg.Version)
	}

	if len(o.cfg.Collectors) == 0 {
		return
	}
	o.collected.Lock()
	defer o.collected.Unlock()
	success := make([]string, 0, len(o.cfg.Collectors))
	for _, c := range o.cfg.Collectors {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		samples, err := safeCollect(cctx, c)
		cancel()
		ok := 0
		if err == nil {
			ok = 1
			for _, s := range samples {
				if validName(s.Name) {
					writeSample(w, s.Name, s.Help, s.Type, s.Value)
				}
			}
		}
		success = append(success, fmt.Sprintf("filehatch_collector_success{collector=%q} %d\n", c.Name, ok))
	}
	fmt.Fprintln(w, "# HELP filehatch_collector_success Whether the last scrape of a collector succeeded.")
	fmt.Fprintln(w, "# TYPE filehatch_collector_success gauge")
	for _, line := range success {
		w.WriteString(line)
	}
}

func safeCollect(ctx context.Context, c Collector) (samples []Sample, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("collector %s panicked", c.Name)
		}
	}()
	if c.Collect == nil {
		return nil, errors.New("nil collector")
	}
	return c.Collect(ctx)
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r == ':' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func writeSample(w *bytes.Buffer, name, help, typ string, v float64) {
	if typ != "counter" {
		typ = "gauge"
	}
	if help != "" {
		fmt.Fprintf(w, "# HELP %s %s\n", name, strings.ReplaceAll(help, "\n", " "))
	}
	fmt.Fprintf(w, "# TYPE %s %s\n%s %s\n", name, typ, name, strconv.FormatFloat(v, 'g', -1, 64))
}

// FileVersionStats mirrors handlers.FileVersionMetrics field-for-field so the
// caller can convert directly: observability.FileVersionStats(handlers.FileVersionMetricsSnapshot()).
type FileVersionStats struct {
	Enabled               bool
	TrackedFiles          int64
	StoredVersions        int64
	StoredBytes           int64
	SnapshotsTotal        uint64
	SnapshotFailuresTotal uint64
	SnapshotsSkippedTotal uint64
	RestoresTotal         uint64
	RestoreFailuresTotal  uint64
	PrunedTotal           uint64
	PruneFailuresTotal    uint64
}

// FileVersionCollector exports file version storage and cleanup metrics.
// The snapshot function must not return per-user or per-path data.
func FileVersionCollector(snapshot func() FileVersionStats) Collector {
	return Collector{Name: "file_versions", Collect: func(ctx context.Context) ([]Sample, error) {
		type result struct{ s FileVersionStats }
		ch := make(chan result, 1)
		go func() { ch <- result{snapshot()} }()
		var m FileVersionStats
		select {
		case r := <-ch:
			m = r.s
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		enabled := 0.0
		if m.Enabled {
			enabled = 1
		}
		return []Sample{
			{"filehatch_file_versions_enabled", "Whether file versioning is enabled.", "gauge", enabled},
			{"filehatch_file_versions_tracked_files", "Files with at least one stored version.", "gauge", float64(m.TrackedFiles)},
			{"filehatch_file_versions_stored", "Stored file versions.", "gauge", float64(m.StoredVersions)},
			{"filehatch_file_versions_stored_bytes", "Bytes used by stored file versions.", "gauge", float64(m.StoredBytes)},
			{"filehatch_file_versions_snapshots_total", "File version snapshots created.", "counter", float64(m.SnapshotsTotal)},
			{"filehatch_file_versions_snapshot_failures_total", "File version snapshot failures.", "counter", float64(m.SnapshotFailuresTotal)},
			{"filehatch_file_versions_snapshots_skipped_total", "File version snapshots skipped by policy.", "counter", float64(m.SnapshotsSkippedTotal)},
			{"filehatch_file_versions_restores_total", "File version restores.", "counter", float64(m.RestoresTotal)},
			{"filehatch_file_versions_restore_failures_total", "File version restore failures.", "counter", float64(m.RestoreFailuresTotal)},
			{"filehatch_file_versions_pruned_total", "File versions removed by retention cleanup.", "counter", float64(m.PrunedTotal)},
			{"filehatch_file_versions_prune_failures_total", "File version retention cleanup failures.", "counter", float64(m.PruneFailuresTotal)},
		}, nil
	}}
}

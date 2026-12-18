package handlers

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/labstack/echo/v4"
)

type fakeElasticServer struct {
	mu       sync.Mutex
	user     string
	pass     string
	docs     map[string]indexedFile
	failMode string // "", "error", "timeout"
	searches int
	bulks    int
}

func newFakeElasticServer(user, pass string) (*fakeElasticServer, *httptest.Server) {
	f := &fakeElasticServer{
		user: user,
		pass: pass,
		docs: make(map[string]indexedFile),
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	return f, srv
}

func (f *fakeElasticServer) setFailMode(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failMode = mode
}

func (f *fakeElasticServer) handle(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || u != f.user || p != f.pass {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	f.mu.Lock()
	mode := f.failMode
	f.mu.Unlock()

	if mode == "error" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if mode == "timeout" {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.HasSuffix(r.URL.Path, "/_bulk"):
		scanner := bufio.NewScanner(r.Body)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		f.mu.Lock()
		f.bulks++
		for scanner.Scan() {
			metaLine := scanner.Bytes()
			if len(bytes.TrimSpace(metaLine)) == 0 {
				continue
			}
			var meta struct {
				Index struct {
					ID string `json:"_id"`
				} `json:"index"`
			}
			if err := json.Unmarshal(metaLine, &meta); err != nil {
				f.mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !scanner.Scan() {
				break
			}
			var doc indexedFile
			if err := json.Unmarshal(scanner.Bytes(), &doc); err != nil {
				f.mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.docs[meta.Index.ID] = doc
		}
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"errors":false}`))

	case strings.HasSuffix(r.URL.Path, "/_refresh"):
		_, _ = w.Write([]byte(`{"_shards":{"total":1,"successful":1,"failed":0}}`))

	case strings.HasSuffix(r.URL.Path, "/_delete_by_query"):
		var req struct {
			Query struct {
				Range struct {
					Generation struct {
						LT int64 `json:"lt"`
					} `json:"generation"`
				} `json:"range"`
			} `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		for id, doc := range f.docs {
			if doc.Generation < req.Query.Range.Generation.LT {
				delete(f.docs, id)
			}
		}
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"timed_out":false,"failures":[]}`))

	case strings.HasSuffix(r.URL.Path, "/_search"):
		var req struct {
			Size  int `json:"size"`
			Query struct {
				Bool struct {
					Filter []map[string]json.RawMessage `json:"filter"`
				} `json:"bool"`
			} `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		allowedScopes := make(map[string]bool)
		var wantGen int64
		var pattern string
		for _, flt := range req.Query.Bool.Filter {
			if raw, ok := flt["terms"]; ok {
				var t struct {
					Scopes []string `json:"scope.keyword"`
				}
				if json.Unmarshal(raw, &t) == nil {
					for _, s := range t.Scopes {
						allowedScopes[s] = true
					}
				}
			}
			if raw, ok := flt["term"]; ok {
				var t struct {
					Gen int64 `json:"generation"`
				}
				if json.Unmarshal(raw, &t) == nil {
					wantGen = t.Gen
				}
			}
			if raw, ok := flt["wildcard"]; ok {
				var t struct {
					Name string `json:"name.keyword"`
				}
				if json.Unmarshal(raw, &t) == nil {
					pattern = strings.Trim(t.Name, "*")
				}
			}
		}

		type hit struct {
			Source indexedFile `json:"_source"`
		}
		var hits []hit
		f.mu.Lock()
		f.searches++
		for _, doc := range f.docs {
			if len(allowedScopes) > 0 && !allowedScopes[doc.Scope] {
				continue
			}
			if wantGen != 0 && doc.Generation != wantGen {
				continue
			}
			if pattern != "" && !strings.Contains(doc.Name, pattern) {
				continue
			}
			hits = append(hits, hit{Source: doc})
			if req.Size > 0 && len(hits) >= req.Size {
				break
			}
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"timed_out": false,
			"_shards":   map[string]int{"total": 1, "successful": 1, "failed": 0},
			"hits":      map[string]any{"hits": hits},
		})

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeElasticServer) searchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.searches
}

func waitForGeneration(t *testing.T, h *Handler, prev int64) int64 {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if v, ok := searchIndexes.Load(h); ok {
			if gen := v.(*elasticSearch).generation.Load(); gen != 0 && gen != prev {
				return gen
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for search index generation > %d", prev)
	return 0
}

func runSearchRequest(t *testing.T, h *Handler, claims *JWTClaims, query string) SearchResponse {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/search?matchType=name&q="+query, nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if claims != nil {
		c.Set("user", claims)
	}
	if err := h.SearchFiles(c); err != nil {
		t.Fatalf("SearchFiles error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp SearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp
}

func TestStartSearchIndexConfigValidation(t *testing.T) {
	h := &Handler{dataRoot: t.TempDir()}

	t.Setenv("FILEHATCH_SEARCH_URL", "")
	t.Setenv("FILEHATCH_SEARCH_USERNAME", "")
	t.Setenv("FILEHATCH_SEARCH_PASSWORD", "")
	if err := h.StartSearchIndex(context.Background()); err != nil {
		t.Fatalf("expected disabled search to return nil, got %v", err)
	}

	t.Setenv("FILEHATCH_SEARCH_URL", "http://127.0.0.1:9200")
	t.Setenv("FILEHATCH_SEARCH_USERNAME", "")
	t.Setenv("FILEHATCH_SEARCH_PASSWORD", "")
	if err := h.StartSearchIndex(context.Background()); err == nil {
		t.Fatalf("expected error when credentials are missing")
	}

	t.Setenv("FILEHATCH_SEARCH_URL", "ftp://127.0.0.1:9200")
	t.Setenv("FILEHATCH_SEARCH_USERNAME", "elastic")
	t.Setenv("FILEHATCH_SEARCH_PASSWORD", "secret")
	if err := h.StartSearchIndex(context.Background()); err == nil {
		t.Fatalf("expected error for unsupported scheme")
	}
}

func TestElasticSearchIndexReconcileAndFallback(t *testing.T) {
	dataRoot := t.TempDir()
	aliceDir := filepath.Join(dataRoot, "users", "alice")
	bobDir := filepath.Join(dataRoot, "users", "bob")
	if err := os.MkdirAll(filepath.Join(aliceDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aliceDir, "docs", "quarterly-report.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aliceDir, ".hidden-report.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bobDir, "bob-report.txt"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}

	fake, srv := newFakeElasticServer("elastic", "pass123")
	defer srv.Close()

	t.Setenv("FILEHATCH_SEARCH_URL", srv.URL)
	t.Setenv("FILEHATCH_SEARCH_USERNAME", "elastic")
	t.Setenv("FILEHATCH_SEARCH_PASSWORD", "pass123")

	h := &Handler{dataRoot: dataRoot}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := h.StartSearchIndex(ctx); err != nil {
		t.Fatalf("StartSearchIndex failed: %v", err)
	}
	if err := h.StartSearchIndex(ctx); err == nil {
		t.Fatalf("expected error on duplicate StartSearchIndex")
	}

	gen1 := waitForGeneration(t, h, 0)
	alice := &JWTClaims{UserID: "u-alice", Username: "alice"}

	// 1. Indexed search returns only alice's non-hidden file (not bob's, not hidden).
	resp := runSearchRequest(t, h, alice, "report")
	if resp.Total != 1 || resp.Results[0].Name != "quarterly-report.txt" || resp.Results[0].Path != "/home/docs/quarterly-report.txt" {
		t.Fatalf("unexpected indexed search results: %+v", resp.Results)
	}
	fake.mu.Lock()
	searchCount := fake.searches
	fake.mu.Unlock()
	if searchCount == 0 {
		t.Fatalf("expected search to hit Elasticsearch backend")
	}

	// 2. Rename/delete + InvalidateSearchIndex reconciles index.
	if err := os.Rename(
		filepath.Join(aliceDir, "docs", "quarterly-report.txt"),
		filepath.Join(aliceDir, "docs", "annual-report.txt"),
	); err != nil {
		t.Fatal(err)
	}
	h.InvalidateSearchIndex()
	waitForGeneration(t, h, gen1)

	resp = runSearchRequest(t, h, alice, "quarterly")
	if resp.Total != 0 {
		t.Fatalf("expected old filename to be removed after reconcile, got %+v", resp.Results)
	}
	resp = runSearchRequest(t, h, alice, "annual")
	if resp.Total != 1 || resp.Results[0].Name != "annual-report.txt" {
		t.Fatalf("expected renamed file in search results, got %+v", resp.Results)
	}

	// 3. Backend 500 error falls back to filesystem search transparently.
	fake.setFailMode("error")
	resp = runSearchRequest(t, h, alice, "annual")
	if resp.Total != 1 || resp.Results[0].Name != "annual-report.txt" {
		t.Fatalf("expected filesystem fallback on ES error, got %+v", resp.Results)
	}

	// 4. Backend timeout falls back to filesystem search within bounded timeout.
	fake.setFailMode("timeout")
	start := time.Now()
	resp = runSearchRequest(t, h, alice, "annual")
	elapsed := time.Since(start)
	if resp.Total != 1 || resp.Results[0].Name != "annual-report.txt" {
		t.Fatalf("expected filesystem fallback on ES timeout, got %+v", resp.Results)
	}
	if elapsed > 2500*time.Millisecond {
		t.Fatalf("expected bounded timeout fallback, took %v", elapsed)
	}
}

func startTestSearchIndex(t *testing.T, h *Handler) (*fakeElasticServer, context.CancelFunc) {
	t.Helper()
	fake, srv := newFakeElasticServer("elastic", "pass123")
	t.Cleanup(srv.Close)
	t.Setenv("FILEHATCH_SEARCH_URL", srv.URL)
	t.Setenv("FILEHATCH_SEARCH_USERNAME", "elastic")
	t.Setenv("FILEHATCH_SEARCH_PASSWORD", "pass123")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := h.StartSearchIndex(ctx); err != nil {
		t.Fatalf("StartSearchIndex failed: %v", err)
	}
	return fake, cancel
}

func TestElasticSearchRechecksSharedACL(t *testing.T) {
	// Fail fast instead of resolving the Compose "valkey" host when this test
	// is the first to create the permission cache.
	t.Setenv("VALKEY_HOST", "127.0.0.1")
	t.Setenv("VALKEY_PORT", "1")
	dataRoot := t.TempDir()
	for _, dir := range []string{filepath.Join(dataRoot, "users", "alice"), filepath.Join(dataRoot, "shared", "team")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dataRoot, "shared", "team", "team-plan.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Handler{dataRoot: dataRoot, db: db}
	fake, _ := startTestSearchIndex(t, h)
	waitForGeneration(t, h, 0)
	alice := &JWTClaims{UserID: "u-acl-alice", Username: "alice"}

	mock.ExpectQuery("SELECT sfm.permission_level").WithArgs("team", alice.UserID).
		WillReturnRows(sqlmock.NewRows([]string{"permission_level", "id"}).AddRow(1, "f-team"))
	resp := runSearchRequest(t, h, alice, "plan")
	if resp.Total != 1 || resp.Results[0].Path != "/shared/team/team-plan.txt" {
		t.Fatalf("expected shared hit for member, got %+v", resp.Results)
	}

	// Membership removed: the admin path invalidates the cache, the index is untouched.
	if cache := GetPermissionCache(); cache != nil {
		cache.InvalidateUser(alice.UserID)
	}
	mock.ExpectQuery("SELECT sfm.permission_level").WithArgs("team", alice.UserID).WillReturnError(sql.ErrNoRows)
	before := fake.searchCount()
	resp = runSearchRequest(t, h, alice, "plan")
	if resp.Total != 0 {
		t.Fatalf("expected no shared hits after revocation, got %+v", resp.Results)
	}
	if fake.searchCount() == before {
		t.Fatalf("expected revocation check to run on the indexed path")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestElasticSearchStaleEntriesAndInvalidateAll(t *testing.T) {
	realRoot := t.TempDir()
	home := filepath.Join(realRoot, "users", "alice")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "gone-report.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Serve the data root through a symlink, as some deployments mount it.
	dataRoot := filepath.Join(t.TempDir(), "data-link")
	if err := os.Symlink(realRoot, dataRoot); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	h := &Handler{dataRoot: dataRoot}
	startTestSearchIndex(t, h)
	gen := waitForGeneration(t, h, 0)
	alice := &JWTClaims{UserID: "u-alice", Username: "alice"}

	if resp := runSearchRequest(t, h, alice, "gone"); resp.Total != 1 {
		t.Fatalf("expected hit through symlinked data root, got %+v", resp.Results)
	}

	// Deleted outside any hook: the stale index entry is dropped by the
	// current-state recheck before the next reconcile.
	if err := os.Remove(filepath.Join(home, "gone-report.txt")); err != nil {
		t.Fatal(err)
	}
	if resp := runSearchRequest(t, h, alice, "gone"); resp.Total != 0 {
		t.Fatalf("expected deleted file to be filtered, got %+v", resp.Results)
	}

	// A file created outside the hooks is found by the filesystem while the
	// index is invalidated, then by the rebuilt index.
	if err := os.WriteFile(filepath.Join(home, "new-report.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	InvalidateAllSearchIndexes()
	if resp := runSearchRequest(t, h, alice, "new-report"); resp.Total != 1 {
		t.Fatalf("expected new file right after invalidation, got %+v", resp.Results)
	}
	waitForGeneration(t, h, gen)
	if resp := runSearchRequest(t, h, alice, "new-report"); resp.Total != 1 {
		t.Fatalf("expected new file from rebuilt index, got %+v", resp.Results)
	}
}

func TestElasticSearchSkipsGlobAndScopedQueries(t *testing.T) {
	dataRoot := t.TempDir()
	home := filepath.Join(dataRoot, "users", "alice", "docs")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "a-report.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{dataRoot: dataRoot}
	fake, _ := startTestSearchIndex(t, h)
	waitForGeneration(t, h, 0)
	alice := &JWTClaims{UserID: "u-alice", Username: "alice"}
	before := fake.searchCount()
	if resp := runSearchRequest(t, h, alice, "*.txt"); resp.Total != 1 {
		t.Fatalf("glob query: %+v", resp.Results)
	}
	if resp := runSearchRequest(t, h, alice, "report&path=/home/docs"); resp.Total != 1 {
		t.Fatalf("scoped query: %+v", resp.Results)
	}
	if fake.searchCount() != before {
		t.Fatalf("glob and scoped queries must use the filesystem")
	}
}

func TestStartSearchIndexRejectsShortInterval(t *testing.T) {
	h := &Handler{dataRoot: t.TempDir()}
	t.Setenv("FILEHATCH_SEARCH_URL", "http://127.0.0.1:9200")
	t.Setenv("FILEHATCH_SEARCH_USERNAME", "elastic")
	t.Setenv("FILEHATCH_SEARCH_PASSWORD", "secret")
	t.Setenv("FILEHATCH_SEARCH_RECONCILE_INTERVAL", "1s")
	if err := h.StartSearchIndex(context.Background()); err == nil {
		t.Fatalf("expected error for interval below 30s")
	}
}

// buildSearchBenchTree creates the representative data set shared by the
// search benchmarks: 40 folders x 125 files, one matching "needle".
func buildSearchBenchTree(b *testing.B) string {
	b.Helper()
	dataRoot := b.TempDir()
	userDir := filepath.Join(dataRoot, "users", "benchuser")
	for d := 0; d < 40; d++ {
		sub := filepath.Join(userDir, fmt.Sprintf("dir-%02d", d))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			b.Fatal(err)
		}
		for f := 0; f < 125; f++ {
			name := fmt.Sprintf("file-%02d-%03d.txt", d, f)
			if d == 10 && f == 12 {
				name = "target-needle-report.txt"
			}
			if err := os.WriteFile(filepath.Join(sub, name), []byte("data"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	return dataRoot
}

// BenchmarkSearchIndexReconcile measures the indexing cost of one full
// reconcile pass over the benchmark tree (bulk build + refresh + cleanup).
func BenchmarkSearchIndexReconcile(b *testing.B) {
	dataRoot := buildSearchBenchTree(b)
	_, srv := newFakeElasticServer("elastic", "pass123")
	defer srv.Close()
	es := &elasticSearch{endpoint: srv.URL, username: "elastic", password: "pass123", client: srv.Client()}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := es.reconcile(context.Background(), dataRoot, int64(i+1)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSearchFilesystemVsElastic(b *testing.B) {
	dataRoot := buildSearchBenchTree(b)

	claims := &JWTClaims{UserID: "u-bench", Username: "benchuser"}
	e := echo.New()

	b.Run("Filesystem", func(b *testing.B) {
		h := &Handler{dataRoot: dataRoot}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			req := httptest.NewRequest(http.MethodGet, "/api/search?matchType=name&q=needle", nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			c.Set("user", claims)
			if err := h.SearchFiles(c); err != nil || rec.Code != http.StatusOK {
				b.Fatalf("search failed: err=%v code=%d", err, rec.Code)
			}
		}
	})

	b.Run("ElasticIndexed", func(b *testing.B) {
		_, srv := newFakeElasticServer("elastic", "pass123")
		defer srv.Close()
		b.Setenv("FILEHATCH_SEARCH_URL", srv.URL)
		b.Setenv("FILEHATCH_SEARCH_USERNAME", "elastic")
		b.Setenv("FILEHATCH_SEARCH_PASSWORD", "pass123")

		h := &Handler{dataRoot: dataRoot}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if err := h.StartSearchIndex(ctx); err != nil {
			b.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if v, ok := searchIndexes.Load(h); ok && v.(*elasticSearch).generation.Load() != 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			req := httptest.NewRequest(http.MethodGet, "/api/search?matchType=name&q=needle", nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			c.Set("user", claims)
			if err := h.SearchFiles(c); err != nil || rec.Code != http.StatusOK {
				b.Fatalf("search failed: err=%v code=%d", err, rec.Code)
			}
		}
	})
}

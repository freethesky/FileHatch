package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const searchIndexName = "/filehatch-search-v1"

var searchIndexes sync.Map // *Handler -> *elasticSearch

type elasticSearch struct {
	endpoint, username, password string
	client                       *http.Client
	generation                   atomic.Int64
	dirty                        atomic.Uint64
	wake                         chan struct{}
}

func (h *Handler) StartSearchIndex(ctx context.Context) error {
	endpoint := strings.TrimRight(os.Getenv("FILEHATCH_SEARCH_URL"), "/")
	if endpoint == "" {
		return nil
	}
	u, err := url.Parse(endpoint)
	username, password := os.Getenv("FILEHATCH_SEARCH_USERNAME"), os.Getenv("FILEHATCH_SEARCH_PASSWORD")
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || username == "" || password == "" {
		return errors.New("invalid FileHatch search endpoint or credentials")
	}
	interval := 5 * time.Minute
	if raw := os.Getenv("FILEHATCH_SEARCH_RECONCILE_INTERVAL"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed < 30*time.Second {
			return errors.New("invalid FILEHATCH_SEARCH_RECONCILE_INTERVAL (minimum 30s)")
		}
		interval = parsed
	}
	es := &elasticSearch{endpoint: endpoint, username: username, password: password, wake: make(chan struct{}, 1), client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if _, exists := searchIndexes.LoadOrStore(h, es); exists {
		return errors.New("FileHatch search index already started")
	}
	go func() {
		defer searchIndexes.Delete(h)
		for ctx.Err() == nil {
			revision := es.dirty.Load()
			generation := time.Now().UnixNano()
			// Updating stable document IDs can expose partial generations until refresh.
			es.generation.Store(0)
			wait := interval
			if err := es.reconcile(ctx, h.dataRoot, generation); err == nil {
				es.generation.Store(generation)
				if es.dirty.Load() != revision {
					es.generation.Store(0)
					wait = 0
				}
			} else if ctx.Err() == nil {
				// Searches keep using the filesystem until a reconcile succeeds.
				log.Printf("[Search] index reconcile failed, using filesystem search: %v", err)
				if wait > 30*time.Second {
					wait = 30 * time.Second
				}
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
			case <-es.wake:
			case <-timer.C:
			}
			timer.Stop()
		}
	}()
	return nil
}

// InvalidateSearchIndex makes searches use the filesystem until the index
// for h has been rebuilt from the current files.
func (h *Handler) InvalidateSearchIndex() {
	if value, ok := searchIndexes.Load(h); ok {
		value.(*elasticSearch).invalidate()
	}
}

// InvalidateAllSearchIndexes is the package-level form for callers without a
// *Handler, such as BroadcastFileChange. It is a no-op when search is disabled.
func InvalidateAllSearchIndexes() {
	searchIndexes.Range(func(_, value any) bool {
		value.(*elasticSearch).invalidate()
		return true
	})
}

func (es *elasticSearch) invalidate() {
	es.dirty.Add(1)
	es.generation.Store(0)
	select {
	case es.wake <- struct{}{}:
	default:
	}
}

func (es *elasticSearch) request(ctx context.Context, path, contentType string, payload []byte, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, es.endpoint+searchIndexName+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.SetBasicAuth(es.username, es.password)
	req.Header.Set("Content-Type", contentType)
	resp, err := es.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("search backend status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(result)
}

type indexedFile struct {
	Scope      string `json:"scope"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Modified   int64  `json:"modified"`
	Directory  bool   `json:"directory"`
	Generation int64  `json:"generation"`
}

func (es *elasticSearch) reconcile(ctx context.Context, dataRoot string, generation int64) error {
	var batch bytes.Buffer
	enc := json.NewEncoder(&batch)
	flush := func() error {
		if batch.Len() == 0 {
			return nil
		}
		var response struct {
			Errors *bool `json:"errors"`
		}
		err := es.request(ctx, "/_bulk", "application/x-ndjson", batch.Bytes(), &response)
		batch.Reset()
		if err != nil {
			return err
		}
		if response.Errors == nil || *response.Errors {
			return errors.New("search bulk indexing failed")
		}
		return nil
	}
	for _, base := range []string{"users", "shared"} {
		parent := filepath.Join(dataRoot, base)
		entries, err := os.ReadDir(parent)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() || (base == "shared" && strings.HasPrefix(entry.Name(), ".")) {
				continue
			}
			root := filepath.Join(parent, entry.Name())
			err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if path == root {
					return nil
				}
				if IsHiddenFile(d.Name()) {
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				scope := base + "/" + entry.Name()
				doc := indexedFile{scope, filepath.ToSlash(rel), strings.ToLower(d.Name()), info.Size(), info.ModTime().UnixMilli(), d.IsDir(), generation}
				id := sha256.Sum256([]byte(scope + "/" + doc.Path))
				fmt.Fprintf(&batch, "{\"index\":{\"_id\":\"%x\"}}\n", id)
				if err := enc.Encode(doc); err != nil {
					return err
				}
				if batch.Len() >= 256<<10 {
					return flush()
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	var refreshed struct {
		Shards struct{ Failed int } `json:"_shards"`
	}
	if err := es.request(ctx, "/_refresh", "application/json", nil, &refreshed); err != nil {
		return err
	}
	if refreshed.Shards.Failed != 0 {
		return errors.New("search index refresh failed")
	}
	payload := []byte(fmt.Sprintf(`{"query":{"range":{"generation":{"lt":%d}}}}`, generation))
	var cleanup struct {
		TimedOut bool              `json:"timed_out"`
		Failures []json.RawMessage `json:"failures"`
	}
	if err := es.request(ctx, "/_delete_by_query?conflicts=proceed", "application/json", payload, &cleanup); err != nil {
		return err
	}
	if cleanup.TimedOut || len(cleanup.Failures) > 0 {
		return errors.New("search cleanup incomplete")
	}
	return nil
}

func (h *Handler) indexedNames(ctx context.Context, path, query string, claims *JWTClaims, limit int) ([]SearchResult, bool) {
	v, ok := searchIndexes.Load(h)
	if !ok || claims == nil || isGlobPattern(query) {
		return nil, false
	}
	es := v.(*elasticSearch)
	generation := es.generation.Load()
	if generation == 0 {
		return nil, false
	}
	// A scoped search and glob patterns use the existing filesystem traversal.
	if path != "/" {
		return nil, false
	}
	targets := map[string]searchTarget{"users/" + claims.Username: {filepath.Join(h.dataRoot, "users", claims.Username), "/home"}}
	for _, target := range h.readableSharedTargets(claims) {
		targets[strings.TrimPrefix(target.DisplayPath, "/")] = target
	}
	scopes := make([]string, 0, len(targets))
	for scope := range targets {
		scopes = append(scopes, scope)
	}
	pattern := "*" + strings.ReplaceAll(query, "\\", "\\\\") + "*"
	filters := []any{map[string]any{"terms": map[string]any{"scope.keyword": scopes}}, map[string]any{"term": map[string]any{"generation": generation}}, map[string]any{"wildcard": map[string]string{"name.keyword": pattern}}}
	payload, err := json.Marshal(map[string]any{"size": limit + 1, "query": map[string]any{"bool": map[string]any{"filter": filters}}})
	if err != nil {
		return nil, false
	}
	var response struct {
		TimedOut bool                  `json:"timed_out"`
		Shards   *struct{ Failed int } `json:"_shards"`
		Hits     *struct {
			Hits []struct {
				Source indexedFile `json:"_source"`
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	if err := es.request(ctx, "/_search", "application/json", payload, &response); err != nil || response.Hits == nil || response.Shards == nil || response.Shards.Failed > 0 || response.TimedOut || len(response.Hits.Hits) > limit {
		return nil, false
	}
	// Index paths were collected without following symlinks; compare against
	// the resolved target roots so a symlinked data root still matches.
	roots := make(map[string]string, len(targets))
	var results []SearchResult
	for _, hit := range response.Hits.Hits {
		doc := hit.Source
		target, ok := targets[doc.Scope]
		if !ok || doc.Generation != generation || !fs.ValidPath(doc.Path) || doc.Path == "." || !filepath.IsLocal(filepath.FromSlash(doc.Path)) {
			continue
		}
		hidden := false
		for _, part := range strings.Split(doc.Path, "/") {
			if IsHiddenFile(part) {
				hidden = true
				break
			}
		}
		if hidden || !matchFileName(filepath.Base(doc.Path), query, false) {
			continue
		}
		root, seen := roots[doc.Scope]
		if !seen {
			if resolved, err := filepath.EvalSymlinks(target.RealPath); err == nil {
				root = resolved
			}
			roots[doc.Scope] = root
		}
		if root == "" {
			continue
		}
		rel := filepath.FromSlash(doc.Path)
		real := filepath.Join(root, rel)
		parent, err := filepath.EvalSymlinks(filepath.Dir(real))
		if err != nil || parent != filepath.Dir(real) {
			continue
		}
		info, err := os.Lstat(real)
		if err != nil {
			continue
		}
		result := SearchResult{Name: info.Name(), Path: filepath.Join(target.DisplayPath, doc.Path), Size: info.Size(), IsDir: info.IsDir(), ModTime: info.ModTime(), MatchType: "name"}
		if !info.IsDir() {
			result.Extension = strings.ToLower(strings.TrimPrefix(filepath.Ext(info.Name()), "."))
			result.MimeType = getMimeType(result.Extension)
		} else if !strings.Contains(doc.Path, "/") {
			result.Size = 0
		}
		results = append(results, result)
	}
	return results, generation == es.generation.Load()
}

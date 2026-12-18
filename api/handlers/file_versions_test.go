package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func useFileVersionStore(t *testing.T, dataRoot string, cfg FileVersionConfig) *FileVersionStore {
	t.Helper()
	s := newFileVersionStore(dataRoot, cfg)
	key := filepath.Clean(dataRoot)
	fileVersionStores.Store(key, s)
	t.Cleanup(func() { fileVersionStores.Delete(key) })
	return s
}

func unlimitedVersionConfig() FileVersionConfig {
	return FileVersionConfig{Enabled: true}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// saveVersioned mimics a supported write path: snapshot, then replace.
func saveVersioned(t *testing.T, dataRoot, path, content string) {
	t.Helper()
	if err := versionedWrite(dataRoot, path, "tester", func() error {
		return os.WriteFile(path, []byte(content), 0644)
	}); err != nil {
		t.Fatalf("versionedWrite: %v", err)
	}
}

func blobContent(t *testing.T, s *FileVersionStore, realPath, versionID string) string {
	t.Helper()
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	fid, f := s.findByRelLocked(s.relPath(realPath))
	key := fid + "/" + versionID
	if f != nil {
		if i := f.indexWithID(versionID); i >= 0 {
			key = blobKeyOf(fid, f.Versions[i])
		}
	}
	s.mu.Unlock()
	p, ok := s.blobPathForKey(key)
	if !ok {
		t.Fatalf("invalid blob key %q", key)
	}
	return readTestFile(t, p)
}

func countBlobFiles(t *testing.T, s *FileVersionStore) int {
	t.Helper()
	n := 0
	_ = filepath.Walk(filepath.Join(s.root, fileVersionBlobsDir), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && !strings.HasSuffix(p, ".tmp") {
			n++
		}
		return nil
	})
	return n
}

func TestFileVersions_SaveFileContentCreatesVersionsAndListsNewestFirst(t *testing.T) {
	ftc := SetupFileTest(t)
	defer ftc.Cleanup()
	s := useFileVersionStore(t, ftc.DataRoot, unlimitedVersionConfig())

	userDir := ftc.CreateTestUser(t, "testuser")
	filePath := filepath.Join(userDir, "doc.txt")
	writeTestFile(t, filePath, "v1")

	for _, body := range []string{"v2", "v3"} {
		req := httptest.NewRequest(http.MethodPut, "/api/files/content/home/doc.txt", strings.NewReader(body))
		rec := httptest.NewRecorder()
		c := CreateAuthenticatedContext(ftc.Echo, rec, req, "1", "testuser", false)
		c.SetParamNames("*")
		c.SetParamValues("home/doc.txt")
		if err := ftc.Handler.SaveFileContent(c); err != nil {
			t.Fatal(err)
		}
		AssertStatus(t, rec, http.StatusOK)
		time.Sleep(2 * time.Millisecond)
	}
	if got := readTestFile(t, filePath); got != "v3" {
		t.Fatalf("current content = %q", got)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/file-versions?path="+url.QueryEscape("/home/doc.txt"), nil)
	rec := httptest.NewRecorder()
	c := CreateAuthenticatedContext(ftc.Echo, rec, req, "1", "testuser", false)
	if err := ftc.Handler.ListFileVersions(c); err != nil {
		t.Fatal(err)
	}
	AssertStatus(t, rec, http.StatusOK)

	var resp struct {
		Versions []map[string]any `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Versions) != 2 {
		t.Fatalf("expected 2 versions, got %d: %s", len(resp.Versions), rec.Body.String())
	}
	for _, v := range resp.Versions {
		if len(v) != 3 || v["id"] == nil || v["createdAt"] == nil || v["size"] == nil {
			t.Fatalf("unexpected version shape: %v", v)
		}
	}
	newest := resp.Versions[0]["id"].(string)
	oldest := resp.Versions[1]["id"].(string)
	if got := blobContent(t, s, filePath, newest); got != "v2" {
		t.Errorf("newest version content = %q, want v2", got)
	}
	if got := blobContent(t, s, filePath, oldest); got != "v1" {
		t.Errorf("oldest version content = %q, want v1", got)
	}
}

func TestFileVersions_RestoreEndpointPreservesCurrentAndRestores(t *testing.T) {
	ftc := SetupFileTest(t)
	defer ftc.Cleanup()
	s := useFileVersionStore(t, ftc.DataRoot, unlimitedVersionConfig())

	userDir := ftc.CreateTestUser(t, "testuser")
	filePath := filepath.Join(userDir, "doc.txt")
	writeTestFile(t, filePath, "v1")
	saveVersioned(t, ftc.DataRoot, filePath, "v2")

	versions, err := s.List(filePath)
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions=%v err=%v", versions, err)
	}

	body := fmt.Sprintf(`{"path":"/home/doc.txt","id":%q}`, versions[0].ID)
	req := httptest.NewRequest(http.MethodPost, "/api/file-versions/restore", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := CreateAuthenticatedContext(ftc.Echo, rec, req, "1", "testuser", false)
	if err := ftc.Handler.RestoreFileVersion(c); err != nil {
		t.Fatal(err)
	}
	AssertStatus(t, rec, http.StatusOK)

	if got := readTestFile(t, filePath); got != "v1" {
		t.Fatalf("restored content = %q, want v1", got)
	}
	// Both entries are stored, but the restored-from version equals the
	// current file and is hidden from the list.
	if n := len(entriesOf(t, s, filePath)); n != 2 {
		t.Fatalf("expected restored-from version plus preserved current, got %d", n)
	}
	after, _ := s.List(filePath)
	if len(after) != 1 {
		t.Fatalf("version identical to the current file should be hidden, got %d", len(after))
	}
	if got := blobContent(t, s, filePath, after[0].ID); got != "v2" {
		t.Errorf("pre-restore content not preserved: %q", got)
	}
}

func TestFileVersions_RestoreEndpointValidation(t *testing.T) {
	ftc := SetupFileTest(t)
	defer ftc.Cleanup()
	useFileVersionStore(t, ftc.DataRoot, unlimitedVersionConfig())
	userDir := ftc.CreateTestUser(t, "testuser")
	writeTestFile(t, filepath.Join(userDir, "doc.txt"), "v1")

	cases := []struct {
		name   string
		body   string
		auth   bool
		status int
	}{
		{"unauthenticated", `{"path":"/home/doc.txt","id":"abc"}`, false, http.StatusUnauthorized},
		{"missing id", `{"path":"/home/doc.txt"}`, true, http.StatusBadRequest},
		{"missing path", `{"id":"abc"}`, true, http.StatusBadRequest},
		{"traversal", `{"path":"/home/../../etc/passwd","id":"abc"}`, true, http.StatusBadRequest},
		{"unknown version", `{"path":"/home/doc.txt","id":"abc"}`, true, http.StatusNotFound},
		{"malformed id", `{"path":"/home/doc.txt","id":"../../x"}`, true, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/file-versions/restore", strings.NewReader(tc.body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			rec := httptest.NewRecorder()
			var c echo.Context
			if tc.auth {
				c = CreateAuthenticatedContext(ftc.Echo, rec, req, "1", "testuser", false)
			} else {
				c = ftc.Echo.NewContext(req, rec)
			}
			if err := ftc.Handler.RestoreFileVersion(c); err != nil {
				t.Fatal(err)
			}
			AssertStatus(t, rec, tc.status)
		})
	}
	if got := readTestFile(t, filepath.Join(userDir, "doc.txt")); got != "v1" {
		t.Fatalf("failed restores changed the file: %q", got)
	}
}

func TestFileVersions_ListRequiresAuthAndIsolatesHomes(t *testing.T) {
	ftc := SetupFileTest(t)
	defer ftc.Cleanup()
	useFileVersionStore(t, ftc.DataRoot, unlimitedVersionConfig())

	alice := ftc.CreateTestUser(t, "alice")
	ftc.CreateTestUser(t, "bob")
	alicePath := filepath.Join(alice, "secret.txt")
	writeTestFile(t, alicePath, "a1")
	saveVersioned(t, ftc.DataRoot, alicePath, "a2")

	req := httptest.NewRequest(http.MethodGet, "/api/file-versions?path=/home/secret.txt", nil)
	rec := httptest.NewRecorder()
	if err := ftc.Handler.ListFileVersions(ftc.Echo.NewContext(req, rec)); err != nil {
		t.Fatal(err)
	}
	AssertStatus(t, rec, http.StatusUnauthorized)

	// Bob's /home resolves to Bob's own directory, so Alice's history is invisible.
	rec = httptest.NewRecorder()
	c := CreateAuthenticatedContext(ftc.Echo, rec, req, "2", "bob", false)
	if err := ftc.Handler.ListFileVersions(c); err != nil {
		t.Fatal(err)
	}
	AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"versions":[]`) {
		t.Fatalf("bob saw versions: %s", rec.Body.String())
	}
}

func TestFileVersions_HistoryFollowsRenameTrashAndRestore(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	orig := filepath.Join(dataRoot, "users", "alice", "a.txt")
	writeTestFile(t, orig, "v1")
	saveVersioned(t, dataRoot, orig, "v2")

	renamed := filepath.Join(dataRoot, "users", "alice", "dir", "b.txt")
	if err := os.MkdirAll(filepath.Dir(renamed), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(orig, renamed); err != nil {
		t.Fatal(err)
	}
	relocateFileVersions(orig, renamed)
	if v, _ := s.List(renamed); len(v) != 1 {
		t.Fatalf("history did not follow rename: %d", len(v))
	}
	if v, _ := s.List(orig); len(v) != 0 {
		t.Fatalf("old path still has history")
	}

	// Folder move: history of files inside follows the folder prefix.
	movedDir := filepath.Join(dataRoot, "users", "alice", "moved")
	if err := moveOrCopy(filepath.Dir(renamed), movedDir); err != nil {
		t.Fatal(err)
	}
	inMoved := filepath.Join(movedDir, "b.txt")
	if v, _ := s.List(inMoved); len(v) != 1 {
		t.Fatalf("history did not follow folder move")
	}

	// Trash and restore go through moveOrCopy.
	trashItem := filepath.Join(dataRoot, "trash", "alice", "123_b.txt")
	if err := os.MkdirAll(filepath.Dir(trashItem), 0755); err != nil {
		t.Fatal(err)
	}
	if err := moveOrCopy(inMoved, trashItem); err != nil {
		t.Fatal(err)
	}
	// A new file at the old location must not inherit the trashed history.
	writeTestFile(t, inMoved, "unrelated")
	if v, _ := s.List(inMoved); len(v) != 0 {
		t.Fatalf("new file inherited trashed history")
	}
	if err := os.Remove(inMoved); err != nil {
		t.Fatal(err)
	}
	if err := moveOrCopy(trashItem, inMoved); err != nil {
		t.Fatal(err)
	}
	v, _ := s.List(inMoved)
	if len(v) != 1 || blobContent(t, s, inMoved, v[0].ID) != "v1" {
		t.Fatalf("history lost across trash restore: %v", v)
	}
}

func TestFileVersions_DeleteThenRecreateStartsFresh(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	p := filepath.Join(dataRoot, "shared", "team", "plan.txt")
	writeTestFile(t, p, "v1")
	saveVersioned(t, dataRoot, p, "v2")
	if countBlobFiles(t, s) != 1 {
		t.Fatalf("expected one blob")
	}

	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	forgetFileVersions(p)
	writeTestFile(t, p, "new")
	if v, _ := s.List(p); len(v) != 0 {
		t.Fatalf("recreated file inherited history: %v", v)
	}
	if n := countBlobFiles(t, s); n != 0 {
		t.Fatalf("blobs not removed on permanent delete: %d", n)
	}
}

func TestFileVersions_RelocateOntoExistingHistoryReplacesIt(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	src := filepath.Join(dataRoot, "users", "u", "src.txt")
	dst := filepath.Join(dataRoot, "users", "u", "dst.txt")
	writeTestFile(t, src, "s1")
	writeTestFile(t, dst, "d1")
	saveVersioned(t, dataRoot, src, "s2")
	saveVersioned(t, dataRoot, dst, "d2")

	if err := moveOrCopy(src, dst); err != nil {
		t.Fatal(err)
	}
	v, _ := s.List(dst)
	if len(v) != 1 || blobContent(t, s, dst, v[0].ID) != "s1" {
		t.Fatalf("destination should carry source history only: %v", v)
	}
	if n := countBlobFiles(t, s); n != 1 {
		t.Fatalf("replaced history blobs not removed: %d", n)
	}
}

func TestFileVersions_RetentionCountAndOwnerQuota(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, FileVersionConfig{Enabled: true, MaxPerFile: 2, OwnerQuotaBytes: 10})

	a := filepath.Join(dataRoot, "users", "alice", "a.txt")
	writeTestFile(t, a, "aaaa")
	for _, c := range []string{"bbbb", "cccc", "dddd"} {
		saveVersioned(t, dataRoot, a, c)
		time.Sleep(2 * time.Millisecond)
	}
	if v, _ := s.List(a); len(v) != 2 {
		t.Fatalf("per-file cap not applied: %d", len(v))
	}

	// Owner quota 10 bytes: a second file of alice pushes out alice's oldest.
	b := filepath.Join(dataRoot, "users", "alice", "b.txt")
	writeTestFile(t, b, "xxxx")
	saveVersioned(t, dataRoot, b, "yyyy")
	va, _ := s.List(a)
	vb, _ := s.List(b)
	if len(vb) != 1 || len(va) != 1 {
		t.Fatalf("owner quota not applied: a=%d b=%d", len(va), len(vb))
	}
	if blobContent(t, s, a, va[0].ID) != "cccc" {
		t.Fatalf("quota removed the wrong version")
	}

	// Other owners are unaffected.
	other := filepath.Join(dataRoot, "shared", "team", "c.txt")
	writeTestFile(t, other, "1234")
	saveVersioned(t, dataRoot, other, "5678")
	if va2, _ := s.List(a); len(va2) != 1 {
		t.Fatalf("other owner's snapshot pruned alice")
	}

	// A file larger than the owner quota is written without a snapshot.
	big := filepath.Join(dataRoot, "users", "alice", "big.bin")
	writeTestFile(t, big, strings.Repeat("z", 50))
	saveVersioned(t, dataRoot, big, "small")
	if v, _ := s.List(big); len(v) != 0 {
		t.Fatalf("oversized file should be skipped")
	}
	if readTestFile(t, big) != "small" {
		t.Fatalf("write must proceed when snapshot is skipped")
	}
	if n := countBlobFiles(t, s); n != 3 {
		t.Fatalf("pruned blobs left on disk: %d", n)
	}

	m := FileVersionMetricsSnapshot()
	if m.SnapshotsSkippedTotal == 0 || m.PrunedTotal == 0 || m.StoredBytes == 0 {
		t.Fatalf("metrics not updated: %+v", m)
	}
}

func TestFileVersions_RestoreOldestWithCapOfOne(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, FileVersionConfig{Enabled: true, MaxPerFile: 1})
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "old")
	saveVersioned(t, dataRoot, p, "new")
	v, _ := s.List(p)
	if len(v) != 1 {
		t.Fatal("expected one version")
	}
	if err := s.Restore(p, v[0].ID, "u"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if readTestFile(t, p) != "old" {
		t.Fatalf("restore content wrong")
	}
	after, _ := s.List(p)
	if len(after) != 1 || blobContent(t, s, p, after[0].ID) != "new" {
		t.Fatalf("pre-restore content should be the kept version: %v", after)
	}
}

func TestFileVersions_SnapshotFailureKeepsCurrentFile(t *testing.T) {
	dataRoot := t.TempDir()
	useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	// Block the version directory with a regular file so MkdirAll fails.
	if err := os.WriteFile(filepath.Join(dataRoot, fileVersionsDirName), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "keep")
	called := false
	err := versionedWrite(dataRoot, p, "u", func() error {
		called = true
		return os.WriteFile(p, []byte("lost"), 0644)
	})
	if err == nil {
		t.Fatal("expected snapshot failure")
	}
	if called {
		t.Fatal("write must not run when the previous version cannot be preserved")
	}
	if readTestFile(t, p) != "keep" {
		t.Fatal("current file changed")
	}
}

func TestFileVersions_FailedWriteRollsBackSnapshot(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "keep")
	err := versionedWrite(dataRoot, p, "u", func() error { return fmt.Errorf("disk full") })
	if err == nil {
		t.Fatal("expected write error")
	}
	if v, _ := s.List(p); len(v) != 0 {
		t.Fatalf("snapshot of failed write kept: %v", v)
	}
	if countBlobFiles(t, s) != 0 {
		t.Fatal("blob of rolled back snapshot left behind")
	}
}

func TestFileVersions_ConcurrentWritesAreSerialized(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "initial")

	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := versionedWrite(dataRoot, p, "u", func() error {
				return os.WriteFile(p, []byte(fmt.Sprintf("w%02d", i)), 0644)
			}); err != nil {
				t.Errorf("write %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	v, err := s.List(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != n {
		t.Fatalf("expected %d versions, got %d", n, len(v))
	}
	seen := map[string]bool{}
	for _, e := range v {
		c := blobContent(t, s, p, e.ID)
		if seen[c] {
			t.Fatalf("duplicate snapshot content %q: writes were not serialized", c)
		}
		seen[c] = true
	}
	if !seen["initial"] {
		t.Fatal("initial content missing from history")
	}
	if countBlobFiles(t, s) != n {
		t.Fatal("blob count does not match index")
	}

	// The persisted index matches memory.
	s2 := newFileVersionStore(dataRoot, unlimitedVersionConfig())
	if v2, _ := s2.List(p); len(v2) != n {
		t.Fatalf("persisted index has %d versions", len(v2))
	}
}

func TestFileVersions_AgeRetentionAndMissingFileGC(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, FileVersionConfig{Enabled: true, RetentionDays: 1})
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "v1")
	saveVersioned(t, dataRoot, p, "v2")

	// Age the version beyond retention.
	s.mu.Lock()
	for _, f := range s.idx.Files {
		for i := range f.Versions {
			f.Versions[i].CreatedAt = time.Now().Add(-48 * time.Hour)
		}
	}
	s.mu.Unlock()
	if v, _ := s.List(p); len(v) != 0 {
		t.Fatal("expired version still listed")
	}
	if err := s.RunRetention(time.Now()); err != nil {
		t.Fatal(err)
	}
	if countBlobFiles(t, s) != 0 {
		t.Fatal("expired blob not pruned")
	}

	// Missing file (deleted outside hooked paths) is collected on the second pass.
	q := filepath.Join(dataRoot, "users", "u", "g.txt")
	writeTestFile(t, q, "g1")
	saveVersioned(t, dataRoot, q, "g2")
	if err := os.Remove(q); err != nil {
		t.Fatal(err)
	}
	if err := s.RunRetention(time.Now()); err != nil {
		t.Fatal(err)
	}
	if countBlobFiles(t, s) != 1 {
		t.Fatal("history removed on first missing pass")
	}
	if err := s.RunRetention(time.Now()); err != nil {
		t.Fatal(err)
	}
	if countBlobFiles(t, s) != 0 {
		t.Fatal("history of missing file not collected on second pass")
	}
}

func TestFileVersions_CorruptIndexIsQuarantined(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	if err := os.MkdirAll(s.root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.indexPath(), []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "v1")
	saveVersioned(t, dataRoot, p, "v2")
	if v, _ := s.List(p); len(v) != 1 {
		t.Fatal("store did not recover from corrupt index")
	}
	matches, _ := filepath.Glob(s.indexPath() + ".corrupt-*")
	if len(matches) != 1 {
		t.Fatalf("corrupt index not quarantined: %v", matches)
	}
}

func TestFileVersions_UnsupportedTargetsAreNotVersioned(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	outside := filepath.Join(t.TempDir(), "ext.txt")
	writeTestFile(t, outside, "x")
	saveVersioned(t, dataRoot, outside, "y")
	trash := filepath.Join(dataRoot, "trash", "u", "t.txt")
	writeTestFile(t, trash, "x")
	saveVersioned(t, dataRoot, trash, "y")
	newFile := filepath.Join(dataRoot, "users", "u", "new.txt")
	if err := os.MkdirAll(filepath.Dir(newFile), 0755); err != nil {
		t.Fatal(err)
	}
	saveVersioned(t, dataRoot, newFile, "first")
	if countBlobFiles(t, s) != 0 {
		t.Fatal("unsupported targets or new files were versioned")
	}

	disabled := t.TempDir()
	ds := useFileVersionStore(t, disabled, FileVersionConfig{Enabled: false})
	dp := filepath.Join(disabled, "users", "u", "f.txt")
	writeTestFile(t, dp, "a")
	saveVersioned(t, disabled, dp, "b")
	if countBlobFiles(t, ds) != 0 {
		t.Fatal("disabled store created versions")
	}
}

func TestLoadFileVersionConfigFromEnv(t *testing.T) {
	t.Setenv("FILE_VERSIONS_ENABLED", "false")
	t.Setenv("FILE_VERSIONS_MAX_PER_FILE", "5")
	t.Setenv("FILE_VERSIONS_RETENTION_DAYS", "0")
	t.Setenv("FILE_VERSIONS_OWNER_QUOTA_MB", "2")
	cfg := LoadFileVersionConfigFromEnv()
	if cfg.Enabled || cfg.MaxPerFile != 5 || cfg.RetentionDays != 0 || cfg.OwnerQuotaBytes != 2*1024*1024 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	t.Setenv("FILE_VERSIONS_MAX_PER_FILE", "-1")
	if LoadFileVersionConfigFromEnv().MaxPerFile != defaultFileVersionsMaxPerFile {
		t.Fatal("negative value should fall back to default")
	}
}

package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- helpers ------------------------------------------------------------------

func captureVersionConfig() FileVersionConfig {
	return FileVersionConfig{Enabled: true, CaptureExternal: true}
}

var captureBaseTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// writeAt writes content out of band (like Samba) with a distinct mtime so
// successive writes are distinguishable regardless of filesystem granularity.
func writeAt(t *testing.T, path, content string, second int) {
	t.Helper()
	writeTestFile(t, path, content)
	mt := captureBaseTime.Add(time.Duration(second) * time.Second)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func mustCapture(t *testing.T, s *FileVersionStore, path string) bool {
	t.Helper()
	ok, err := s.CaptureExternal(path, versionCaptureActor)
	if err != nil {
		t.Fatalf("capture %s: %v", path, err)
	}
	return ok
}

func listContents(t *testing.T, s *FileVersionStore, path string) []string {
	t.Helper()
	v, err := s.List(path)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(v))
	for _, e := range v {
		out = append(out, blobContent(t, s, path, e.ID))
	}
	return out
}

func entriesOf(t *testing.T, s *FileVersionStore, path string) []FileVersionEntry {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		t.Fatal(err)
	}
	_, f := s.findByRelLocked(s.relPath(path))
	if f == nil {
		return nil
	}
	return append([]FileVersionEntry(nil), f.Versions...)
}

func baselineOf(t *testing.T, s *FileVersionStore, path string) *FileVersionEntry {
	t.Helper()
	for _, e := range entriesOf(t, s, path) {
		if e.Baseline {
			e := e
			return &e
		}
	}
	return nil
}

func countBaselines(t *testing.T, s *FileVersionStore) int {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range s.idx.Files {
		for _, v := range f.Versions {
			if v.Baseline {
				n++
			}
		}
	}
	return n
}

// fakeCaptureClock fires timers only when Advance is called, in the caller's
// goroutine, so the debounce tests are deterministic.
type fakeCaptureClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*fakeCaptureTimer
}

type fakeCaptureTimer struct {
	c       *fakeCaptureClock
	at      time.Duration
	f       func()
	stopped bool
	fired   bool
}

func (c *fakeCaptureClock) AfterFunc(d time.Duration, f func()) versionCaptureTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeCaptureTimer{c: c, at: c.now + d, f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeCaptureTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	active := !t.stopped && !t.fired
	t.stopped = true
	return active
}

func (c *fakeCaptureClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now + d
	for {
		var next *fakeCaptureTimer
		for _, t := range c.timers {
			if t.stopped || t.fired || t.at > target {
				continue
			}
			if next == nil || t.at < next.at {
				next = t
			}
		}
		if next == nil {
			break
		}
		c.now = next.at
		next.fired = true
		c.mu.Unlock()
		next.f()
		c.mu.Lock()
	}
	c.now = target
	live := c.timers[:0]
	for _, t := range c.timers {
		if !t.stopped && !t.fired {
			live = append(live, t)
		}
	}
	c.timers = live
	c.mu.Unlock()
}

// settle advances past the quiet period and the stability check.
func settle(c *fakeCaptureClock) {
	c.Advance(versionCaptureQuiet)
	c.Advance(versionCaptureStable)
}

// --- capture, list and restore ------------------------------------------------

func TestCapture_BaselineHiddenThenPromotedAndRestorable(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	p := filepath.Join(dataRoot, "users", "alice", "doc.txt")

	writeAt(t, p, "v1", 1)
	if !mustCapture(t, s, p) {
		t.Fatal("first SMB write should store a baseline")
	}
	if got := listContents(t, s, p); len(got) != 0 {
		t.Fatalf("baseline must be hidden: %v", got)
	}
	b := baselineOf(t, s, p)
	if b == nil || b.CreatedBy != "smb" || b.Hash == "" {
		t.Fatalf("baseline entry wrong: %+v", b)
	}
	if err := s.Restore(p, b.ID, "alice"); !errors.Is(err, ErrFileVersionNotFound) {
		t.Fatalf("restoring a baseline must be rejected: %v", err)
	}
	// Duplicate events for the unchanged file store nothing.
	if mustCapture(t, s, p) {
		t.Fatal("unchanged file captured twice")
	}

	writeAt(t, p, "v2", 2)
	mustCapture(t, s, p)
	if got := listContents(t, s, p); len(got) != 1 || got[0] != "v1" {
		t.Fatalf("after second SMB write the first content must be listed: %v", got)
	}
	writeAt(t, p, "v3", 3)
	mustCapture(t, s, p)
	if got := listContents(t, s, p); strings.Join(got, ",") != "v2,v1" {
		t.Fatalf("list should be newest first: %v", got)
	}

	v, _ := s.List(p)
	if err := s.Restore(p, v[1].ID, "alice"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if readTestFile(t, p) != "v1" {
		t.Fatal("restore did not write v1")
	}
	// The pre-restore content was the baseline: promoted, not copied again.
	if got := listContents(t, s, p); strings.Join(got, ",") != "v3,v2" {
		t.Fatalf("v1 equals the current file and must be hidden: %v", got)
	}
	if n := countBlobFiles(t, s); n != 3 {
		t.Fatalf("expected one blob per distinct content, got %d", n)
	}
	// Restore marked its own write: the watcher event is skipped.
	if mustCapture(t, s, p) {
		t.Fatal("restore write must be recorded as a self write")
	}
}

func TestCapture_ListHidesAndRestoreRejectsCurrentContent(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "aaaa")
	saveVersioned(t, dataRoot, p, "bbbb")
	v, _ := s.List(p)
	if len(v) != 1 {
		t.Fatal("expected one version")
	}
	// An out-of-band write brings the old content back.
	writeAt(t, p, "aaaa", 5)
	if got, _ := s.List(p); len(got) != 0 {
		t.Fatalf("version identical to the current file must be hidden: %v", got)
	}
	if err := s.Restore(p, v[0].ID, "u"); !errors.Is(err, ErrFileVersionNotFound) {
		t.Fatalf("restoring the current content must be rejected: %v", err)
	}
	// The hash cache answers repeated lists without rehashing a changed file.
	writeAt(t, p, "cccc", 6)
	if got, _ := s.List(p); len(got) != 1 {
		t.Fatalf("after a change the version is visible again: %v", got)
	}
}

func TestCapture_APISnapshotsShareBlobsForSameContent(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "aaaa")
	saveVersioned(t, dataRoot, p, "bbbb") // stores aaaa
	saveVersioned(t, dataRoot, p, "aaaa") // stores bbbb
	saveVersioned(t, dataRoot, p, "bbbb") // stores aaaa again: shared blob
	if e := entriesOf(t, s, p); len(e) != 3 {
		t.Fatalf("expected three entries, got %d", len(e))
	}
	if n := countBlobFiles(t, s); n != 2 {
		t.Fatalf("same content must share one blob, got %d blobs", n)
	}
	// Same content twice in a row adds no entry.
	writeTestFile(t, p, "aaaa")
	saveVersioned(t, dataRoot, p, "cccc")
	if e := entriesOf(t, s, p); len(e) != 3 {
		t.Fatalf("snapshot identical to the latest version must be skipped: %d", len(e))
	}
}

func TestCapture_SizeLimitAndDisabled(t *testing.T) {
	dataRoot := t.TempDir()
	cfg := captureVersionConfig()
	cfg.CaptureMaxBytes = 8
	s := useFileVersionStore(t, dataRoot, cfg)
	big := filepath.Join(dataRoot, "users", "u", "big.bin")
	writeAt(t, big, strings.Repeat("x", 20), 1)
	before := FileVersionMetricsSnapshot().SnapshotsSkippedTotal
	if mustCapture(t, s, big) {
		t.Fatal("file over FILE_VERSIONS_CAPTURE_MAX_MB must not be captured")
	}
	if FileVersionMetricsSnapshot().SnapshotsSkippedTotal <= before {
		t.Fatal("skip not counted")
	}

	off := t.TempDir()
	cfg = captureVersionConfig()
	cfg.CaptureExternal = false
	so := useFileVersionStore(t, off, cfg)
	q := filepath.Join(off, "users", "u", "f.txt")
	writeAt(t, q, "x", 1)
	if mustCapture(t, so, q) || countBlobFiles(t, so) != 0 {
		t.Fatal("capture must be off when FILE_VERSIONS_CAPTURE_EXTERNAL=false")
	}
	// Paths outside homes and shared drives are never captured.
	r := filepath.Join(dataRoot, "trash", "u", "t.txt")
	writeAt(t, r, "x", 1)
	if mustCapture(t, s, r) {
		t.Fatal("trash must not be captured")
	}
}

// --- budget and shared blobs (R2) ------------------------------------------

func TestCapture_BaselineBudgetOverflowKeepsRealVersions(t *testing.T) {
	dataRoot := t.TempDir()
	cfg := captureVersionConfig()
	cfg.CaptureBaselineBytes = 30
	s := useFileVersionStore(t, dataRoot, cfg)

	a := filepath.Join(dataRoot, "users", "alice", "a.txt")
	writeTestFile(t, a, "a-0000000")
	for i := 1; i <= 3; i++ {
		saveVersioned(t, dataRoot, a, fmt.Sprintf("a-%07d", i))
	}
	for i := 0; i < 20; i++ {
		p := filepath.Join(dataRoot, "users", "alice", "bulk", fmt.Sprintf("f%02d.txt", i))
		writeAt(t, p, fmt.Sprintf("bulk-%05d", i), i+1)
		mustCapture(t, s, p)
	}
	got := listContents(t, s, a)
	if strings.Join(got, ",") != "a-0000002,a-0000001,a-0000000" {
		t.Fatalf("real versions lost to baseline budget: %v", got)
	}
	if n := countBaselines(t, s); n != 3 {
		t.Fatalf("baseline budget of 30 bytes should keep 3 baselines of 10 bytes, got %d", n)
	}
	// The newest baselines are kept.
	last := filepath.Join(dataRoot, "users", "alice", "bulk", "f19.txt")
	if baselineOf(t, s, last) == nil {
		t.Fatal("newest baseline evicted")
	}
	if n := countBlobFiles(t, s); n != 3+3 {
		t.Fatalf("evicted baseline blobs not deleted: %d", n)
	}
}

func TestCapture_BulkSMBCreatesKeepOtherFilesHistory(t *testing.T) {
	dataRoot := t.TempDir()
	cfg := captureVersionConfig()
	cfg.OwnerQuotaBytes = 40
	cfg.MaxPerFile = 20
	cfg.CaptureBaselineBytes = 50
	s := useFileVersionStore(t, dataRoot, cfg)

	a := filepath.Join(dataRoot, "users", "alice", "report.txt")
	writeTestFile(t, a, "r-0000000")
	for i := 1; i <= 3; i++ {
		saveVersioned(t, dataRoot, a, fmt.Sprintf("r-%07d", i))
	}
	paths := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		p := filepath.Join(dataRoot, "users", "alice", "copy", fmt.Sprintf("f%03d.txt", i))
		writeAt(t, p, fmt.Sprintf("copy-%05d", i), i+1)
		paths = append(paths, p)
	}
	s.captureBatch(paths, versionCaptureActor)

	if got := listContents(t, s, a); len(got) != 3 {
		t.Fatalf("bulk SMB create erased real history: %v", got)
	}
	for _, v := range entriesOf(t, s, a) {
		if blobContent(t, s, a, v.ID) == "" {
			t.Fatal("real version blob missing")
		}
	}
	if n := countBaselines(t, s); n != 5 {
		t.Fatalf("baseline budget not applied: %d", n)
	}
}

func TestCapture_SharedBlobPruningKeepsOtherRestorable(t *testing.T) {
	t.Run("version pruned, baseline keeps blob", func(t *testing.T) {
		dataRoot := t.TempDir()
		cfg := captureVersionConfig()
		cfg.RetentionDays = 1
		s := useFileVersionStore(t, dataRoot, cfg)
		p := filepath.Join(dataRoot, "users", "u", "f.txt")
		writeTestFile(t, p, "one")
		saveVersioned(t, dataRoot, p, "zzz") // version "one"
		writeAt(t, p, "one", 1)              // SMB brings "one" back
		mustCapture(t, s, p)
		b := baselineOf(t, s, p)
		if b == nil || b.Blob == "" {
			t.Fatalf("baseline should share the version blob: %+v", b)
		}
		if countBlobFiles(t, s) != 1 {
			t.Fatal("shared content stored twice")
		}
		// Age the real version out.
		s.mu.Lock()
		for _, f := range s.idx.Files {
			for i := range f.Versions {
				if !f.Versions[i].Baseline {
					f.Versions[i].CreatedAt = time.Now().Add(-72 * time.Hour)
				}
			}
		}
		s.mu.Unlock()
		if err := s.RunRetention(time.Now()); err != nil {
			t.Fatal(err)
		}
		if countBlobFiles(t, s) != 1 {
			t.Fatal("blob still referenced by the baseline was deleted")
		}
		writeAt(t, p, "two", 2)
		mustCapture(t, s, p)
		v, _ := s.List(p)
		if len(v) != 1 || blobContent(t, s, p, v[0].ID) != "one" {
			t.Fatalf("promoted baseline not listed: %v", v)
		}
		if err := s.Restore(p, v[0].ID, "u"); err != nil || readTestFile(t, p) != "one" {
			t.Fatalf("promoted baseline not restorable: %v", err)
		}
	})

	t.Run("baseline pruned, version keeps blob", func(t *testing.T) {
		dataRoot := t.TempDir()
		s := useFileVersionStore(t, dataRoot, captureVersionConfig())
		p := filepath.Join(dataRoot, "users", "u", "f.txt")
		writeTestFile(t, p, "one")
		saveVersioned(t, dataRoot, p, "zzz")
		writeAt(t, p, "one", 1)
		mustCapture(t, s, p) // baseline shares the blob of version "one"
		// API overwrite: the baseline duplicates the latest version and is dropped.
		saveVersioned(t, dataRoot, p, "three")
		if baselineOf(t, s, p) != nil {
			t.Fatal("duplicate baseline should be dropped")
		}
		v, _ := s.List(p)
		if len(v) != 1 || blobContent(t, s, p, v[0].ID) != "one" {
			t.Fatalf("version lost with the baseline: %v", v)
		}
		if err := s.Restore(p, v[0].ID, "u"); err != nil || readTestFile(t, p) != "one" {
			t.Fatalf("version not restorable after baseline prune: %v", err)
		}
	})

	t.Run("forget deletes shared blob once unreferenced", func(t *testing.T) {
		dataRoot := t.TempDir()
		s := useFileVersionStore(t, dataRoot, captureVersionConfig())
		p := filepath.Join(dataRoot, "users", "u", "f.txt")
		writeTestFile(t, p, "one")
		saveVersioned(t, dataRoot, p, "zzz")
		writeAt(t, p, "one", 1)
		mustCapture(t, s, p)
		forgetFileVersions(p)
		if n := countBlobFiles(t, s); n != 0 {
			t.Fatalf("permanent delete left %d blobs", n)
		}
	})
}

// --- identity -----------------------------------------------------------------

func TestCapture_RecreateAfterMissingStartsNewIdentity(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	p := filepath.Join(dataRoot, "shared", "team", "plan.txt")
	writeAt(t, p, "secret-1", 1)
	mustCapture(t, s, p)
	writeAt(t, p, "secret-2", 2)
	mustCapture(t, s, p)
	if len(listContents(t, s, p)) != 1 {
		t.Fatal("setup: expected one version")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	s.MarkMissing(p) // watcher Remove
	writeAt(t, p, "another-file", 3)
	mustCapture(t, s, p) // watcher Create
	if got := listContents(t, s, p); len(got) != 0 {
		t.Fatalf("recreated file inherited history: %v", got)
	}
	if n := countBlobFiles(t, s); n != 1 {
		t.Fatalf("old identity blobs not released: %d", n)
	}
}

func TestCapture_APIRenameHistorySurvivesWatcherEvents(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	oldP := filepath.Join(dataRoot, "users", "u", "a.txt")
	newP := filepath.Join(dataRoot, "users", "u", "b.txt")
	writeAt(t, oldP, "one", 1)
	mustCapture(t, s, oldP)
	writeAt(t, oldP, "two", 2)
	mustCapture(t, s, oldP)

	// API rename relocates history; the watcher then sees Rename(old) and
	// Create(new). Neither cuts the relocated history (missingSince is only
	// set on history whose file is gone).
	if err := os.Rename(oldP, newP); err != nil {
		t.Fatal(err)
	}
	relocateFileVersions(oldP, newP)
	s.MarkMissing(oldP)
	s.MarkMissing(newP) // spurious: file exists, must not mark
	mustCapture(t, s, newP)
	if got := listContents(t, s, newP); len(got) != 1 || got[0] != "one" {
		t.Fatalf("history lost after API rename: %v", got)
	}
	writeAt(t, newP, "three", 3)
	mustCapture(t, s, newP)
	if got := listContents(t, s, newP); strings.Join(got, ",") != "two,one" {
		t.Fatalf("history does not continue after rename: %v", got)
	}
}

func TestCapture_SMBRenameRelocatesByHashWithinOwnerOnly(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	x := filepath.Join(dataRoot, "users", "alice", "x.txt")
	y := filepath.Join(dataRoot, "users", "alice", "y.txt")
	writeAt(t, x, "one", 1)
	mustCapture(t, s, x)
	writeAt(t, x, "two", 2)
	mustCapture(t, s, x)
	if err := os.Rename(x, y); err != nil {
		t.Fatal(err)
	}
	// Create(new) is handled before Remove(old): the missing file is found.
	mustCapture(t, s, y)
	if got := listContents(t, s, y); len(got) != 1 || got[0] != "one" {
		t.Fatalf("SMB rename should carry history: %v", got)
	}

	// Another owner never receives the history.
	m := filepath.Join(dataRoot, "users", "bob", "m.txt")
	n := filepath.Join(dataRoot, "users", "carol", "m.txt")
	writeAt(t, m, "b1", 1)
	mustCapture(t, s, m)
	writeAt(t, m, "b2", 2)
	mustCapture(t, s, m)
	if err := os.MkdirAll(filepath.Dir(n), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(m, n); err != nil {
		t.Fatal(err)
	}
	s.MarkMissing(m)
	mustCapture(t, s, n)
	if got := listContents(t, s, n); len(got) != 0 {
		t.Fatalf("history crossed owners: %v", got)
	}
}

// --- self writes ------------------------------------------------------------

func TestCapture_SelfWriteFileMark(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "up.txt")
	writeAt(t, p, "uploaded", 1)
	MarkVersionSelfWrite(p)
	if mustCapture(t, s, p) {
		t.Fatal("API write captured")
	}
	writeAt(t, p, "smb-edit", 2) // same size, later mtime
	if !mustCapture(t, s, p) {
		t.Fatal("SMB write after an API write must be captured")
	}
}

func TestCapture_FolderMoveScanSkipsSelfWrites(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	src := filepath.Join(dataRoot, "users", "u", "src")
	dst := filepath.Join(dataRoot, "users", "u", "dst")
	files := []string{"a.txt", "sub/b.txt", "sub/deep/c.txt"}
	for i, f := range files {
		writeAt(t, filepath.Join(src, filepath.FromSlash(f)), "content-"+f, i+1)
	}
	if err := moveOrCopy(src, dst); err != nil { // API move (marks dst)
		t.Fatal(err)
	}

	clock := &fakeCaptureClock{}
	capture := newVersionCapturer(s, clock)
	fw, err := newFileWatcherWithCapture(dataRoot, nil, capture)
	if err != nil {
		t.Fatal(err)
	}
	defer fw.watcher.Close()
	fw.watchNewDir(dst) // what the event loop does on Create(dst)
	if capture.pendingCount() != len(files) {
		t.Fatalf("scan should feed every child file, got %d", capture.pendingCount())
	}
	settle(clock)
	if n := capture.processReady(); n != len(files) {
		t.Fatalf("expected %d stable files, got %d", len(files), n)
	}
	if n := countBaselines(t, s); n != 0 {
		t.Fatalf("API folder move created %d baselines", n)
	}

	// A later SMB edit inside the moved folder is still captured.
	edited := filepath.Join(dst, "sub", "b.txt")
	writeTestFile(t, edited, "smb edit")
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(edited, future, future); err != nil {
		t.Fatal(err)
	}
	capture.notify(edited)
	settle(clock)
	capture.processReady()
	if baselineOf(t, s, edited) == nil {
		t.Fatal("SMB edit after the move not captured")
	}
}

func TestCapture_SelfWriteActiveCopyAndCopyFile(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	dst := filepath.Join(dataRoot, "users", "u", "big-copy")
	end := beginVersionSelfWrite(dst)
	p := filepath.Join(dst, "part.bin")
	writeAt(t, p, "partial", 1)
	if mustCapture(t, s, p) {
		t.Fatal("file inside a running API copy captured")
	}
	end()
	if mustCapture(t, s, p) {
		t.Fatal("file written by the finished copy captured")
	}

	a := filepath.Join(dataRoot, "users", "u", "orig.txt")
	b := filepath.Join(dataRoot, "users", "u", "copy.txt")
	writeAt(t, a, "orig", 1)
	if err := copyFile(a, b); err != nil {
		t.Fatal(err)
	}
	if mustCapture(t, s, b) {
		t.Fatal("API copy captured")
	}
}

// --- debounce pipeline ------------------------------------------------------

func TestCapturer_TrailingDebounceAndStability(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	clock := &fakeCaptureClock{}
	c := newVersionCapturer(s, clock)
	p := filepath.Join(dataRoot, "users", "u", "f.txt")

	writeAt(t, p, "a", 1)
	c.notify(p)
	clock.Advance(versionCaptureQuiet - 100*time.Millisecond)
	c.notify(p) // still being written: timer restarts
	clock.Advance(versionCaptureQuiet - 100*time.Millisecond)
	if n := c.processReady(); n != 0 {
		t.Fatal("captured before the path was quiet")
	}
	clock.Advance(200 * time.Millisecond) // quiet: first stability check
	if n := c.processReady(); n != 0 {
		t.Fatal("captured after a single stability check")
	}
	// The file grows between the checks without an event (slow writer).
	writeAt(t, p, "ab", 2)
	clock.Advance(versionCaptureStable)
	if n := c.processReady(); n != 0 {
		t.Fatal("captured an unstable file")
	}
	clock.Advance(versionCaptureStable)
	if n := c.processReady(); n != 1 {
		t.Fatal("stable file not captured")
	}
	if b := baselineOf(t, s, p); b == nil || b.Size != 2 {
		t.Fatalf("captured the wrong state: %+v", b)
	}

	// A burst of events produces one capture.
	for i := 0; i < 10; i++ {
		writeAt(t, p, strings.Repeat("c", i+3), 10+i)
		c.notify(p)
	}
	settle(clock)
	if n := c.processReady(); n != 1 {
		t.Fatalf("burst produced %d captures", n)
	}
	if got := listContents(t, s, p); len(got) != 1 || got[0] != "ab" {
		t.Fatalf("burst history wrong: %v", got)
	}

	// Removal is resolved when quiet: the history is marked missing.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	c.notify(p)
	clock.Advance(versionCaptureQuiet)
	s.mu.Lock()
	_, f := s.findByRelLocked(s.relPath(p))
	missing := f != nil && !f.missingSince.IsZero()
	s.mu.Unlock()
	if !missing {
		t.Fatal("removed file not marked missing")
	}
	c.close()
	c.notify(p)
	if c.pendingCount() != 0 {
		t.Fatal("closed capturer accepted events")
	}
}

func TestCapturer_SafeSaveRenameIsAModification(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	clock := &fakeCaptureClock{}
	c := newVersionCapturer(s, clock)
	p := filepath.Join(dataRoot, "users", "u", "doc.docx")
	writeAt(t, p, "draft-1", 1)
	c.notify(p)
	settle(clock)
	c.processReady()

	// Editor save: rename original away, rename temp onto original.
	backup := p + "~backup"
	tmp := filepath.Join(filepath.Dir(p), "~tmp1234")
	writeAt(t, tmp, "draft-2", 2)
	if err := os.Rename(p, backup); err != nil {
		t.Fatal(err)
	}
	c.notify(p) // Rename(original)
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	c.notify(p) // Create(original)
	_ = os.Remove(backup)
	settle(clock)
	c.processReady()
	if got := listContents(t, s, p); len(got) != 1 || got[0] != "draft-1" {
		t.Fatalf("safe save lost history: %v", got)
	}
}

func TestCapture_ConcurrentCapturesAndAPIWrites(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		p := filepath.Join(dataRoot, "users", "u", fmt.Sprintf("f%d.txt", i))
		writeAt(t, p, fmt.Sprintf("start-%d", i), 1)
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				content := fmt.Sprintf("api-%d-%d", i, j)
				if err := versionedWrite(dataRoot, p, "u", func() error {
					return os.WriteFile(p, []byte(content), 0644)
				}); err != nil {
					t.Error(err)
				}
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if _, err := s.CaptureExternal(p, versionCaptureActor); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	s2 := newFileVersionStore(dataRoot, captureVersionConfig())
	for i := 0; i < 8; i++ {
		p := filepath.Join(dataRoot, "users", "u", fmt.Sprintf("f%d.txt", i))
		v, err := s2.List(p)
		if err != nil || len(v) == 0 {
			t.Fatalf("persisted history missing for %s: %v", p, err)
		}
		for _, e := range v {
			if blobContent(t, s2, p, e.ID) == "" {
				t.Fatal("listed version without blob")
			}
		}
	}
}

// --- watcher integration (real fsnotify) -------------------------------------

func TestWatcher_ExcludesVersionStoreAndScansRecursiveCreate(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	for _, d := range []string{
		filepath.Join(dataRoot, "users", "alice"),
		filepath.Join(dataRoot, fileVersionsDirName, fileVersionBlobsDir, "x"),
		filepath.Join(dataRoot, ".uploads"),
		filepath.Join(dataRoot, "users", "alice", ".trash"),
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	clock := &fakeCaptureClock{}
	capture := newVersionCapturer(s, clock)
	fw, err := newFileWatcherWithCapture(dataRoot, nil, capture)
	if err != nil {
		t.Fatal(err)
	}
	if err := fw.Start(); err != nil {
		t.Fatal(err)
	}
	defer fw.Stop()

	for _, w := range fw.watcher.WatchList() {
		if strings.Contains(w, fileVersionsDirName) || strings.Contains(w, ".uploads") || strings.Contains(w, ".trash") {
			t.Fatalf("excluded directory watched: %s", w)
		}
	}

	// mkdir -p + immediate write: only Create(a) reaches the event loop
	// before b, c and the file exist; the post-Add scan must find them.
	deep := filepath.Join(dataRoot, "users", "alice", "a", "b", "c")
	if err := os.MkdirAll(deep, 0755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(deep, "f.txt")
	if err := os.WriteFile(f, []byte("deep"), 0644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !capture.hasPath(f) {
		if time.Now().After(deadline) {
			t.Fatal("file created inside a new directory tree was not queued for capture")
		}
		time.Sleep(20 * time.Millisecond)
	}
	watched := map[string]bool{}
	for _, w := range fw.watcher.WatchList() {
		watched[w] = true
	}
	if !watched[deep] {
		t.Fatalf("nested directory not watched: %v", fw.watcher.WatchList())
	}
	// Later writes in the nested directory produce events directly.
	g := filepath.Join(deep, "g.txt")
	if err := os.WriteFile(g, []byte("later"), 0644); err != nil {
		t.Fatal(err)
	}
	for !capture.hasPath(g) {
		if time.Now().After(deadline) {
			t.Fatal("write in watched nested directory not seen")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// --- compatibility ------------------------------------------------------------

// legacyFileVersionEntry and legacyFileVersionIndex are the index types of the
// previous release (before watcher capture).
type legacyFileVersionEntry struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
	CreatedBy string    `json:"createdBy,omitempty"`
}

type legacyFileVersionIndex struct {
	Files map[string]*struct {
		Path     string                   `json:"path"`
		Versions []legacyFileVersionEntry `json:"versions"`
	} `json:"files"`
}

func TestFileVersions_OlderReaderIgnoresNewFields(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "one")
	saveVersioned(t, dataRoot, p, "two")
	writeAt(t, p, "one", 1)
	mustCapture(t, s, p) // baseline with hash, blob and srcModTime fields

	data, err := os.ReadFile(s.indexPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"hash"`, `"blob"`, `"baseline"`, `"srcModTime"`} {
		if !strings.Contains(string(data), field) {
			t.Fatalf("index lacks new field %s", field)
		}
	}
	var old legacyFileVersionIndex
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatalf("older reader cannot parse the index: %v", err)
	}
	entries := entriesOf(t, s, p)
	for _, f := range old.Files {
		if f.Path != "users/u/f.txt" || len(f.Versions) != len(entries) {
			t.Fatalf("older reader sees a different index: %+v", f)
		}
		ids := []string{}
		for _, v := range f.Versions {
			ids = append(ids, v.ID)
		}
		want := []string{}
		for _, v := range entries {
			want = append(want, v.ID)
		}
		sort.Strings(ids)
		sort.Strings(want)
		if strings.Join(ids, ",") != strings.Join(want, ",") {
			t.Fatalf("ids differ: %v vs %v", ids, want)
		}
	}
}

func TestFileVersions_LegacyIndexLoadsAndHashesLazily(t *testing.T) {
	dataRoot := t.TempDir()
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "current")
	fid, vid := "abcdef012345", "legacy-1"
	blob := filepath.Join(dataRoot, fileVersionsDirName, fileVersionBlobsDir, fid, vid)
	writeTestFile(t, blob, "older")
	idx := legacyFileVersionIndex{Files: map[string]*struct {
		Path     string                   `json:"path"`
		Versions []legacyFileVersionEntry `json:"versions"`
	}{fid: {Path: "users/u/f.txt", Versions: []legacyFileVersionEntry{{ID: vid, CreatedAt: time.Now().UTC(), Size: 5, CreatedBy: "u"}}}}}
	data, _ := json.Marshal(idx)
	writeTestFile(t, filepath.Join(dataRoot, fileVersionsDirName, fileVersionIndexName), string(data))

	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	v, err := s.List(p)
	if err != nil || len(v) != 1 || blobContent(t, s, p, vid) != "older" {
		t.Fatalf("legacy index not readable: %v %v", v, err)
	}
	// The current content equals the legacy version: hash computed lazily.
	writeAt(t, p, "older", 1)
	if got, _ := s.List(p); len(got) != 0 {
		t.Fatal("legacy version identical to current should be hidden")
	}
	if e := entriesOf(t, s, p); len(e) != 1 || e[0].Hash == "" {
		t.Fatalf("lazy hash not stored: %+v", e)
	}
	// An API snapshot of the same content reuses the legacy blob.
	writeAt(t, p, "newer", 2)
	saveVersioned(t, dataRoot, p, "older")
	if n := countBlobFiles(t, s); n != 2 {
		t.Fatalf("expected legacy blob + one new blob, got %d", n)
	}
}

func TestFileVersions_OrphanBlobSweep(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "keep")
	saveVersioned(t, dataRoot, p, "new")
	orphanOld := filepath.Join(s.blobsRoot(), "deadbeef", "old-1")
	orphanNew := filepath.Join(s.blobsRoot(), "deadbeef", "new-1")
	writeTestFile(t, orphanOld, "x")
	writeTestFile(t, orphanNew, "y")
	old := time.Now().Add(-2 * fileVersionOrphanGrace)
	if err := os.Chtimes(orphanOld, old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.RunRetention(time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orphanOld); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old orphan blob not swept")
	}
	if _, err := os.Stat(orphanNew); err != nil {
		t.Fatal("recent unreferenced blob must survive the grace period")
	}
	if v, _ := s.List(p); len(v) != 1 || blobContent(t, s, p, v[0].ID) != "keep" {
		t.Fatal("referenced blob swept")
	}
}

func TestLoadFileVersionConfigFromEnv_Capture(t *testing.T) {
	cfg := LoadFileVersionConfigFromEnv()
	if !cfg.CaptureExternal || cfg.CaptureMaxBytes != 64*1024*1024 || cfg.CaptureBaselineBytes != 1024*1024*1024 {
		t.Fatalf("unexpected capture defaults: %+v", cfg)
	}
	t.Setenv("FILE_VERSIONS_CAPTURE_EXTERNAL", "false")
	t.Setenv("FILE_VERSIONS_CAPTURE_MAX_MB", "8")
	t.Setenv("FILE_VERSIONS_CAPTURE_BASELINE_MB", "0")
	cfg = LoadFileVersionConfigFromEnv()
	if cfg.CaptureExternal || cfg.CaptureMaxBytes != 8*1024*1024 || cfg.CaptureBaselineBytes != 0 {
		t.Fatalf("unexpected capture config: %+v", cfg)
	}
	t.Setenv("FILE_VERSIONS_CAPTURE_EXTERNAL", "maybe")
	if !LoadFileVersionConfigFromEnv().CaptureExternal {
		t.Fatal("invalid boolean should keep the default")
	}
}

func TestCapture_HashCacheRewriteInSameMtimeTick(t *testing.T) {
	dataRoot := t.TempDir()
	s := useFileVersionStore(t, dataRoot, captureVersionConfig())
	p := filepath.Join(dataRoot, "users", "u", "f.txt")
	writeTestFile(t, p, "aaaa")
	saveVersioned(t, dataRoot, p, "bbbb") // version aaaa
	tick := time.Now().Truncate(time.Second)
	set := func(content string) {
		writeTestFile(t, p, content)
		if err := os.Chtimes(p, tick, tick); err != nil {
			t.Fatal(err)
		}
	}
	set("cccc")
	if got, _ := s.List(p); len(got) != 1 {
		t.Fatalf("version should be visible: %v", got)
	}
	// Same size and same mtime as the cached state, different content.
	set("aaaa")
	if got, _ := s.List(p); len(got) != 0 {
		t.Fatalf("racy cache entry returned a stale hash: %v", got)
	}
}

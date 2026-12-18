package handlers

// File version history for local storage.
//
// Before a supported write path replaces the bytes of an existing local file,
// the previous content is copied into <dataRoot>/.file-versions/blobs. Metadata
// lives in a single JSON index (<dataRoot>/.file-versions/index.json) written
// with temp-file + rename, the same pattern the trash index uses.
//
// Identity rules:
//   - History is keyed by a generated file ID whose current location is the
//     real path relative to dataRoot. Renames, moves, trash and trash restore
//     go through moveOrCopy / explicit hooks that call relocateFileVersions, so
//     history follows the file.
//   - Permanent deletes call forgetFileVersions, so a new file created later
//     with the same name starts without history.
//   - Deletes and renames seen only by the watcher (SMB) mark the history
//     missing. A file created again at a path whose history is marked missing
//     starts a new identity and does not inherit that history.
//   - Owner (quota scope) is derived from the path: users/<u> and trash/<u> are
//     "user:<u>", shared/<drive> is "shared:<drive>".
//
// Out-of-band writers (SMB, WebDAV, direct host edits) bypass the API, so the
// content before their write cannot be copied. The watcher instead captures
// the content after such a write as a "baseline" entry. A baseline is hidden
// from the list, cannot be restored (it equals the current file), has its own
// per-owner budget (FILE_VERSIONS_CAPTURE_BASELINE_MB) and is excluded from
// the per-file count limit and the owner quota. When the file changes again
// the baseline is promoted to a normal previous version.
//
// Blobs: an entry's content lives in blobs/<fileID>/<versionID>, or, when the
// entry has a "blob" field, in the blob of another entry of the same file with
// the same content hash. A blob is deleted only when no entry references it.
// Entries written by older versions have no hash; it is computed lazily.
//
// Failure policy: if copying the previous content fails, the write is refused
// so the current file is never replaced without its history. If a single file
// is larger than the owner quota, the snapshot is skipped and the write
// proceeds (counted in FileVersionMetrics.SnapshotsSkippedTotal).

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	fileVersionsDirName  = ".file-versions"
	fileVersionIndexName = "index.json"
	fileVersionBlobsDir  = "blobs"

	defaultFileVersionsMaxPerFile    = 20
	defaultFileVersionsRetentionDays = 30
	defaultFileVersionsOwnerQuotaMB  = 1024
	defaultFileVersionsCaptureMaxMB  = 64
	defaultFileVersionsBaselineMB    = 1024

	// fileVersionRelocateWindow is how long a history marked missing by the
	// watcher can still be moved to a new path that has the same content.
	fileVersionRelocateWindow = 2 * time.Minute
	// fileVersionOrphanGrace protects blobs whose index entry is not yet
	// committed from the orphan sweep.
	fileVersionOrphanGrace  = time.Hour
	fileVersionHashCacheCap = 8192
)

// ErrFileVersionNotFound is returned when the requested version does not exist
// for the file at the given path.
var ErrFileVersionNotFound = errors.New("file version not found")

// FileVersionConfig controls retention and quota.
type FileVersionConfig struct {
	Enabled bool
	// MaxPerFile caps versions kept per file (0 = unlimited). Baselines are
	// not counted.
	MaxPerFile int
	// RetentionDays removes versions older than this (0 = no age limit).
	RetentionDays int
	// OwnerQuotaBytes caps history bytes per owner (0 = unlimited). Baselines
	// are not counted.
	OwnerQuotaBytes int64
	// CaptureExternal enables the watcher-based capture of out-of-band writes.
	CaptureExternal bool
	// CaptureMaxBytes skips watcher capture of larger files (0 = unlimited).
	CaptureMaxBytes int64
	// CaptureBaselineBytes caps baseline bytes per owner (0 = unlimited).
	CaptureBaselineBytes int64
}

// LoadFileVersionConfigFromEnv reads FILE_VERSIONS_* environment variables.
//
//	FILE_VERSIONS_ENABLED              default true
//	FILE_VERSIONS_MAX_PER_FILE         default 20   (0 = unlimited)
//	FILE_VERSIONS_RETENTION_DAYS       default 30   (0 = no age limit)
//	FILE_VERSIONS_OWNER_QUOTA_MB       default 1024 (0 = unlimited)
//	FILE_VERSIONS_CAPTURE_EXTERNAL     default true (watcher capture of SMB writes)
//	FILE_VERSIONS_CAPTURE_MAX_MB       default 64   (0 = unlimited)
//	FILE_VERSIONS_CAPTURE_BASELINE_MB  default 1024 (0 = unlimited)
func LoadFileVersionConfigFromEnv() FileVersionConfig {
	cfg := FileVersionConfig{
		Enabled:              true,
		MaxPerFile:           defaultFileVersionsMaxPerFile,
		RetentionDays:        defaultFileVersionsRetentionDays,
		OwnerQuotaBytes:      defaultFileVersionsOwnerQuotaMB * 1024 * 1024,
		CaptureExternal:      true,
		CaptureMaxBytes:      defaultFileVersionsCaptureMaxMB * 1024 * 1024,
		CaptureBaselineBytes: defaultFileVersionsBaselineMB * 1024 * 1024,
	}
	if b, ok := envBool("FILE_VERSIONS_ENABLED"); ok {
		cfg.Enabled = b
	}
	if n, ok := envNonNegativeInt("FILE_VERSIONS_MAX_PER_FILE"); ok {
		cfg.MaxPerFile = n
	}
	if n, ok := envNonNegativeInt("FILE_VERSIONS_RETENTION_DAYS"); ok {
		cfg.RetentionDays = n
	}
	if n, ok := envNonNegativeInt("FILE_VERSIONS_OWNER_QUOTA_MB"); ok {
		cfg.OwnerQuotaBytes = int64(n) * 1024 * 1024
	}
	if b, ok := envBool("FILE_VERSIONS_CAPTURE_EXTERNAL"); ok {
		cfg.CaptureExternal = b
	}
	if n, ok := envNonNegativeInt("FILE_VERSIONS_CAPTURE_MAX_MB"); ok {
		cfg.CaptureMaxBytes = int64(n) * 1024 * 1024
	}
	if n, ok := envNonNegativeInt("FILE_VERSIONS_CAPTURE_BASELINE_MB"); ok {
		cfg.CaptureBaselineBytes = int64(n) * 1024 * 1024
	}
	return cfg
}

func envBool(name string) (bool, bool) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return false, false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		LogWarn("Ignoring invalid file version setting", "name", name)
		return false, false
	}
	return b, true
}

func envNonNegativeInt(name string) (int, bool) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		LogWarn("Ignoring invalid file version setting", "name", name)
		return 0, false
	}
	return n, true
}

// FileVersionEntry is one stored previous version (or a hidden baseline).
// Fields after CreatedBy were added for watcher capture; they are omitted when
// empty, and older readers ignore them.
type FileVersionEntry struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
	CreatedBy string    `json:"createdBy,omitempty"`

	// Hash is the hex SHA-256 of the content ("" until computed lazily).
	Hash string `json:"hash,omitempty"`
	// Blob is "<fileID>/<versionID>" of a shared blob; "" means the entry's
	// own blob at blobs/<fileID>/<ID>.
	Blob string `json:"blob,omitempty"`
	// Baseline marks a copy of the current content captured after an
	// out-of-band write. Hidden from List and never restorable.
	Baseline bool `json:"baseline,omitempty"`
	// SrcModTime is the source file mtime (UnixNano) a baseline was taken at.
	SrcModTime int64 `json:"srcModTime,omitempty"`
}

type versionedFile struct {
	Path     string             `json:"path"` // slash path relative to dataRoot
	Versions []FileVersionEntry `json:"versions"`

	missingSince time.Time // in-memory only; used by the two-pass GC
}

func (f *versionedFile) baselineIndex() int {
	for i := range f.Versions {
		if f.Versions[i].Baseline {
			return i
		}
	}
	return -1
}

func (f *versionedFile) latestRealIndex() int {
	best := -1
	for i := range f.Versions {
		if f.Versions[i].Baseline {
			continue
		}
		if best < 0 || !f.Versions[i].CreatedAt.Before(f.Versions[best].CreatedAt) {
			best = i
		}
	}
	return best
}

func (f *versionedFile) indexWithHash(hash string) int {
	if hash == "" {
		return -1
	}
	for i := range f.Versions {
		if f.Versions[i].Hash == hash {
			return i
		}
	}
	return -1
}

type fileVersionIndex struct {
	Files map[string]*versionedFile `json:"files"` // fileID -> file
}

type hashCacheEntry struct {
	size  int64
	mtime int64
	hash  string
	at    int64 // UnixNano when the hash was computed
}

// fileVersionRacyWindow: a cached hash is trusted only when the file's mtime
// was at least this much older than the moment it was hashed. A rewrite in
// the same mtime tick (coarse filesystem timestamps) with the same size would
// otherwise return the old hash (the "racily clean" problem).
const fileVersionRacyWindow = 2 * time.Second

// FileVersionStore manages version history under one data root.
type FileVersionStore struct {
	dataRoot string
	root     string
	cfg      FileVersionConfig
	now      func() time.Time

	mu            sync.Mutex // guards idx, dirty, pendingDelete and the index file
	idx           *fileVersionIndex
	dirty         bool     // in-memory changes not yet saved (batched captures)
	pendingDelete []string // blob keys to delete after the next flush

	hashMu sync.Mutex
	hashes map[string]hashCacheEntry // real path -> hash at (size, mtime)
}

// --- metrics ---------------------------------------------------------------

var fileVersionCounters struct {
	snapshots        atomic.Uint64
	snapshotFailures atomic.Uint64
	snapshotsSkipped atomic.Uint64
	restores         atomic.Uint64
	restoreFailures  atomic.Uint64
	pruned           atomic.Uint64
	pruneFailures    atomic.Uint64
}

// FileVersionMetrics is the read-only metrics contract for the monitoring
// integration. Gauges are summed across stores; counters are process totals.
// It intentionally carries no user names, file names or paths. Watcher
// captures count as snapshots; StoredVersions excludes hidden baselines and
// StoredBytes counts every stored blob once.
type FileVersionMetrics struct {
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

// FileVersionMetricsSnapshot returns current file version metrics.
func FileVersionMetricsSnapshot() FileVersionMetrics {
	m := FileVersionMetrics{
		SnapshotsTotal:        fileVersionCounters.snapshots.Load(),
		SnapshotFailuresTotal: fileVersionCounters.snapshotFailures.Load(),
		SnapshotsSkippedTotal: fileVersionCounters.snapshotsSkipped.Load(),
		RestoresTotal:         fileVersionCounters.restores.Load(),
		RestoreFailuresTotal:  fileVersionCounters.restoreFailures.Load(),
		PrunedTotal:           fileVersionCounters.pruned.Load(),
		PruneFailuresTotal:    fileVersionCounters.pruneFailures.Load(),
	}
	eachFileVersionStore(func(s *FileVersionStore) {
		if s.cfg.Enabled {
			m.Enabled = true
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.loadLocked(); err != nil {
			return
		}
		seen := map[string]bool{}
		for fid, f := range s.idx.Files {
			m.TrackedFiles++
			for _, v := range f.Versions {
				if !v.Baseline {
					m.StoredVersions++
				}
				if k := blobKeyOf(fid, v); !seen[k] {
					seen[k] = true
					m.StoredBytes += v.Size
				}
			}
		}
	})
	return m
}

// --- registry --------------------------------------------------------------

var fileVersionStores sync.Map // cleaned dataRoot -> *FileVersionStore

// fileVersionStoreFor returns the store for dataRoot, creating it with the
// environment configuration on first use.
func fileVersionStoreFor(dataRoot string) *FileVersionStore {
	if dataRoot == "" {
		return nil
	}
	key := filepath.Clean(dataRoot)
	if s, ok := fileVersionStores.Load(key); ok {
		return s.(*FileVersionStore)
	}
	s, _ := fileVersionStores.LoadOrStore(key, newFileVersionStore(key, LoadFileVersionConfigFromEnv()))
	return s.(*FileVersionStore)
}

func newFileVersionStore(dataRoot string, cfg FileVersionConfig) *FileVersionStore {
	dataRoot = filepath.Clean(dataRoot)
	return &FileVersionStore{
		dataRoot: dataRoot,
		root:     filepath.Join(dataRoot, fileVersionsDirName),
		cfg:      cfg,
		now:      time.Now,
		hashes:   map[string]hashCacheEntry{},
	}
}

func eachFileVersionStore(fn func(*FileVersionStore)) {
	fileVersionStores.Range(func(_, v any) bool {
		fn(v.(*FileVersionStore))
		return true
	})
}

// relocateFileVersions moves history from oldReal (file or folder prefix) to
// newReal. Called after a successful rename/move/trash/restore.
func relocateFileVersions(oldReal, newReal string) {
	if oldReal == "" || newReal == "" {
		return
	}
	eachFileVersionStore(func(s *FileVersionStore) {
		if err := s.Relocate(oldReal, newReal); err != nil {
			fileVersionCounters.pruneFailures.Add(1)
			LogError("File version relocate failed", err)
		}
	})
}

// forgetFileVersions removes history for realPath (file or folder prefix).
// Called after a successful permanent delete.
func forgetFileVersions(realPath string) {
	if realPath == "" {
		return
	}
	eachFileVersionStore(func(s *FileVersionStore) {
		if err := s.Forget(realPath); err != nil {
			fileVersionCounters.pruneFailures.Add(1)
			LogError("File version cleanup failed", err)
		}
	})
}

// --- paths -----------------------------------------------------------------

// relPath returns the slash path of realPath relative to the data root, or ""
// when realPath is outside it.
func (s *FileVersionStore) relPath(realPath string) string {
	abs, err := filepath.Abs(realPath)
	if err != nil {
		return ""
	}
	root, err := filepath.Abs(s.dataRoot)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(rel)
}

func (s *FileVersionStore) realPathForRel(rel string) string {
	return filepath.Join(s.dataRoot, filepath.FromSlash(rel))
}

// versionOwnerForRel derives the quota owner from a relative path.
func versionOwnerForRel(rel string) string {
	parts := strings.SplitN(rel, "/", 3)
	if len(parts) < 2 || parts[1] == "" {
		return ""
	}
	switch parts[0] {
	case "users", "trash":
		return "user:" + parts[1]
	case "shared":
		return "shared:" + parts[1]
	}
	return ""
}

// versionableRel reports whether a file at rel may receive new snapshots:
// only regular files inside a user home or a shared drive.
func versionableRel(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) < 3 {
		return false
	}
	return parts[0] == "users" || parts[0] == "shared"
}

func relHasPrefix(rel, prefix string) bool {
	return rel == prefix || strings.HasPrefix(rel, prefix+"/")
}

func (s *FileVersionStore) blobsRoot() string {
	return filepath.Join(s.root, fileVersionBlobsDir)
}

func (s *FileVersionStore) blobDir(fileID string) string {
	return filepath.Join(s.blobsRoot(), fileID)
}

func (s *FileVersionStore) blobPath(fileID, versionID string) string {
	return filepath.Join(s.blobDir(fileID), versionID)
}

// blobKeyOf returns the "<fileID>/<versionID>" key of the blob holding v.
func blobKeyOf(fileID string, v FileVersionEntry) string {
	if v.Blob != "" {
		return v.Blob
	}
	return fileID + "/" + v.ID
}

func validBlobKey(key string) bool {
	fid, vid, ok := strings.Cut(key, "/")
	return ok && validVersionID(fid) && validVersionID(vid)
}

func (s *FileVersionStore) blobPathForKey(key string) (string, bool) {
	fid, vid, ok := strings.Cut(key, "/")
	if !ok || !validVersionID(fid) || !validVersionID(vid) {
		return "", false
	}
	return s.blobPath(fid, vid), true
}

func newVersionToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

func newVersionID(now time.Time) string {
	return strconv.FormatInt(now.UnixNano(), 36) + "-" + newVersionToken(4)
}

func validVersionID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r == '-') {
			return false
		}
	}
	return true
}

// --- index persistence -----------------------------------------------------

func (s *FileVersionStore) indexPath() string {
	return filepath.Join(s.root, fileVersionIndexName)
}

func (s *FileVersionStore) loadLocked() error {
	if s.idx != nil {
		return nil
	}
	data, err := os.ReadFile(s.indexPath())
	if errors.Is(err, os.ErrNotExist) {
		s.idx = &fileVersionIndex{Files: map[string]*versionedFile{}}
		return nil
	}
	if err != nil {
		return err
	}
	idx := &fileVersionIndex{}
	if err := json.Unmarshal(data, idx); err != nil {
		// Keep the damaged index for manual recovery and start fresh so writes
		// are not blocked. Existing blobs stay on disk.
		quarantine := s.indexPath() + ".corrupt-" + strconv.FormatInt(time.Now().Unix(), 10)
		if renameErr := os.Rename(s.indexPath(), quarantine); renameErr != nil {
			return fmt.Errorf("file version index unreadable: %w", err)
		}
		LogError("File version index was corrupt and has been quarantined", err)
		idx = &fileVersionIndex{}
	}
	if idx.Files == nil {
		idx.Files = map[string]*versionedFile{}
	}
	// Ignore shared-blob references that do not have the expected shape.
	for _, f := range idx.Files {
		for i := range f.Versions {
			if f.Versions[i].Blob != "" && !validBlobKey(f.Versions[i].Blob) {
				f.Versions[i].Blob = ""
			}
		}
	}
	s.idx = idx
	return nil
}

func (s *FileVersionStore) saveLocked() error {
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(s.idx)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.root, ".index-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.indexPath())
}

// commitLocked saves the index; on failure it drops the in-memory copy so the
// next access reloads the last good state from disk.
func (s *FileVersionStore) commitLocked() error {
	s.dirty = false
	if err := s.saveLocked(); err != nil {
		s.idx = nil
		return err
	}
	return nil
}

func (s *FileVersionStore) findByRelLocked(rel string) (string, *versionedFile) {
	for id, f := range s.idx.Files {
		if f.Path == rel {
			return id, f
		}
	}
	return "", nil
}

// liveIdentityLocked returns the history registered at rel. History marked
// missing (deleted or renamed outside the API) is dropped instead: a file at
// that path now is a new identity. Dropped blob keys are appended to removed.
func (s *FileVersionStore) liveIdentityLocked(rel string, removed *[]string) (string, *versionedFile) {
	id, f := s.findByRelLocked(rel)
	if f == nil || f.missingSince.IsZero() {
		return id, f
	}
	for _, v := range f.Versions {
		*removed = append(*removed, blobKeyOf(id, v))
	}
	delete(s.idx.Files, id)
	return "", nil
}

// unreferencedLocked returns the keys in candidates that no entry references.
func (s *FileVersionStore) unreferencedLocked(candidates []string) []string {
	if len(candidates) == 0 || s.idx == nil {
		return nil
	}
	refs := map[string]bool{}
	for fid, f := range s.idx.Files {
		for _, v := range f.Versions {
			refs[blobKeyOf(fid, v)] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, k := range candidates {
		if refs[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// finishLocked commits the index and returns the removed blob keys that are
// no longer referenced. The caller unlocks and passes them to deleteBlobKeys.
func (s *FileVersionStore) finishLocked(removed []string) ([]string, error) {
	if err := s.commitLocked(); err != nil {
		return nil, err
	}
	return s.unreferencedLocked(removed), nil
}

func (s *FileVersionStore) deleteBlobKeys(keys []string) {
	for _, k := range keys {
		p, ok := s.blobPathForKey(k)
		if !ok {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			fileVersionCounters.pruneFailures.Add(1)
			LogWarn("File version blob cleanup failed", "error", err.Error())
			continue
		}
		fileVersionCounters.pruned.Add(1)
		_ = os.Remove(filepath.Dir(p)) // removes the directory only when empty
	}
}

// --- hashing ---------------------------------------------------------------

func hashFileContent(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// currentHash returns the content hash of realPath, cached by (size, mtime).
func (s *FileVersionStore) currentHash(realPath string, info os.FileInfo) (string, error) {
	key := filepath.Clean(realPath)
	size, mtime := info.Size(), info.ModTime().UnixNano()
	s.hashMu.Lock()
	if e, ok := s.hashes[key]; ok && e.size == size && e.mtime == mtime && mtime <= e.at-int64(fileVersionRacyWindow) {
		s.hashMu.Unlock()
		return e.hash, nil
	}
	s.hashMu.Unlock()
	h, err := hashFileContent(key)
	if err != nil {
		return "", err
	}
	// Cache only when the file did not change while it was read.
	if after, err := os.Lstat(key); err == nil && after.Size() == size && after.ModTime().UnixNano() == mtime {
		s.rememberHash(key, size, mtime, h)
	}
	return h, nil
}

func (s *FileVersionStore) rememberHash(realPath string, size, mtime int64, hash string) {
	s.hashMu.Lock()
	defer s.hashMu.Unlock()
	if len(s.hashes) >= fileVersionHashCacheCap {
		s.hashes = map[string]hashCacheEntry{}
	}
	s.hashes[filepath.Clean(realPath)] = hashCacheEntry{size: size, mtime: mtime, hash: hash, at: time.Now().UnixNano()}
}

// ensureHashes computes missing hashes of the entries of the file at rel whose
// size equals size (size < 0: all entries). Blobs are read without holding
// s.mu; the results are saved with the index.
func (s *FileVersionStore) ensureHashes(rel string, size int64) {
	type todo struct{ id, key string }
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return
	}
	fid, f := s.findByRelLocked(rel)
	var work []todo
	if f != nil {
		for _, v := range f.Versions {
			if v.Hash == "" && (size < 0 || v.Size == size) {
				work = append(work, todo{v.ID, blobKeyOf(fid, v)})
			}
		}
	}
	s.mu.Unlock()
	if len(work) == 0 {
		return
	}
	got := map[string]string{}
	for _, w := range work {
		p, ok := s.blobPathForKey(w.key)
		if !ok {
			continue
		}
		if h, err := hashFileContent(p); err == nil {
			got[w.id] = h
		}
	}
	if len(got) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return
	}
	f, ok := s.idx.Files[fid]
	if !ok {
		return
	}
	changed := false
	for i := range f.Versions {
		if h, ok := got[f.Versions[i].ID]; ok && f.Versions[i].Hash == "" {
			f.Versions[i].Hash = h
			changed = true
		}
	}
	if changed {
		if err := s.commitLocked(); err != nil {
			LogWarn("File version hash save failed", "error", err.Error())
		}
	}
}

// stageBlob copies realPath into a temporary file in the blobs directory and
// returns its name, size and content hash. The caller removes the file unless
// it was renamed into place.
func (s *FileVersionStore) stageBlob(realPath string) (string, int64, string, error) {
	dir := s.blobsRoot()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", 0, "", err
	}
	src, err := os.Open(realPath)
	if err != nil {
		return "", 0, "", err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(dir, ".blob-*.tmp")
	if err != nil {
		return "", 0, "", err
	}
	tmpName := tmp.Name()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), src)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return "", 0, "", err
	}
	return tmpName, n, hex.EncodeToString(h.Sum(nil)), nil
}

// placeBlob moves a staged blob to blobs/<fileID>/<versionID>.
func (s *FileVersionStore) placeBlob(tmpName, fileID, versionID string) error {
	if err := os.MkdirAll(s.blobDir(fileID), 0700); err != nil {
		return err
	}
	return os.Rename(tmpName, s.blobPath(fileID, versionID))
}

// retireBaselineLocked turns the baseline of f into a normal previous version
// created at "at", or drops it when the latest previous version already has
// the same content. Returns blob keys to check for deletion.
func (s *FileVersionStore) retireBaselineLocked(fileID string, f *versionedFile, at time.Time, actor string) []string {
	bi := f.baselineIndex()
	if bi < 0 {
		return nil
	}
	b := f.Versions[bi]
	if li := f.latestRealIndex(); li >= 0 && f.Versions[li].Hash != "" && f.Versions[li].Hash == b.Hash {
		f.Versions = append(f.Versions[:bi], f.Versions[bi+1:]...)
		return []string{blobKeyOf(fileID, b)}
	}
	if at.Before(b.CreatedAt) {
		at = b.CreatedAt
	}
	f.Versions[bi].Baseline = false
	f.Versions[bi].SrcModTime = 0
	f.Versions[bi].CreatedAt = at.UTC()
	if actor != "" {
		f.Versions[bi].CreatedBy = actor
	}
	return nil
}

// --- snapshot --------------------------------------------------------------

// snapshotLocked preserves the current content of realPath before an API
// write. The caller must hold LockCompletionPath(realPath). It returns a
// rollback function that undoes the change (no-op when nothing was stored).
//
// The content is stored once per file: if a baseline already holds it, the
// baseline is promoted; if the latest previous version holds it, nothing is
// added; if another entry holds it, the new entry shares that blob.
func (s *FileVersionStore) snapshotLocked(realPath, actor string) (func(), error) {
	noop := func() {}
	if s == nil || !s.cfg.Enabled {
		return noop, nil
	}
	rel := s.relPath(realPath)
	if rel == "" || !versionableRel(rel) {
		return noop, nil
	}
	info, err := os.Lstat(realPath)
	if errors.Is(err, os.ErrNotExist) {
		return noop, nil // new file: nothing to preserve
	}
	if err != nil {
		fileVersionCounters.snapshotFailures.Add(1)
		return noop, err
	}
	if !info.Mode().IsRegular() {
		return noop, nil // directories, symlinks and devices are never copied
	}
	if s.cfg.OwnerQuotaBytes > 0 && info.Size() > s.cfg.OwnerQuotaBytes {
		fileVersionCounters.snapshotsSkipped.Add(1)
		LogWarn("File version skipped: file exceeds owner history quota", "size", info.Size())
		return noop, nil
	}

	s.ensureHashes(rel, info.Size())
	tmpName, size, hash, err := s.stageBlob(realPath)
	if err != nil {
		fileVersionCounters.snapshotFailures.Add(1)
		return noop, fmt.Errorf("preserve previous version: %w", err)
	}
	defer os.Remove(tmpName) // no-op after placeBlob
	s.rememberHash(realPath, info.Size(), info.ModTime().UnixNano(), hash)

	now := s.now().UTC()
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		fileVersionCounters.snapshotFailures.Add(1)
		return noop, err
	}
	var removed []string
	fileID, f := s.liveIdentityLocked(rel, &removed)
	if f == nil {
		fileID = newVersionToken(12)
		f = &versionedFile{Path: rel}
		s.idx.Files[fileID] = f
	}
	f.Path = rel
	f.missingSince = time.Time{}

	var undo snapshotUndo
	if bi := f.baselineIndex(); bi >= 0 {
		if f.Versions[bi].Hash == hash {
			// The baseline already holds the current content.
			undo.promoted = f.Versions[bi]
			undo.hasPromoted = true
			removed = append(removed, s.retireBaselineLocked(fileID, f, now, actor)...)
			if f.indexWithID(undo.promoted.ID) < 0 {
				undo.hasPromoted = false // dropped as a duplicate of the latest version
			}
			hash = "" // nothing more to store
		} else {
			// Stale baseline: its content was replaced by an uncaptured write.
			removed = append(removed, s.retireBaselineLocked(fileID, f, info.ModTime(), "")...)
		}
	}
	keepID := ""
	if hash != "" {
		li := f.latestRealIndex()
		if li < 0 || f.Versions[li].Hash != hash {
			entry := FileVersionEntry{ID: newVersionID(now), CreatedAt: now, Size: size, CreatedBy: actor, Hash: hash}
			if si := f.indexWithHash(hash); si >= 0 {
				entry.Blob = blobKeyOf(fileID, f.Versions[si])
			} else if err := s.placeBlob(tmpName, fileID, entry.ID); err != nil {
				if len(f.Versions) == 0 {
					delete(s.idx.Files, fileID)
				}
				s.mu.Unlock()
				fileVersionCounters.snapshotFailures.Add(1)
				return noop, fmt.Errorf("preserve previous version: %w", err)
			}
			f.Versions = append(f.Versions, entry)
			undo.addedID = entry.ID
			keepID = entry.ID
		}
	} else if undo.hasPromoted {
		keepID = undo.promoted.ID
	}
	if len(f.Versions) == 0 {
		delete(s.idx.Files, fileID)
	}
	removed = append(removed, s.applyRetentionLocked(versionOwnerForRel(rel), fileID, keepID, now)...)
	del, err := s.finishLocked(removed)
	s.mu.Unlock()
	if err != nil {
		if undo.addedID != "" && f.indexWithID(undo.addedID) >= 0 {
			if p, ok := s.blobPathForKey(fileID + "/" + undo.addedID); ok {
				_ = os.Remove(p)
			}
		}
		fileVersionCounters.snapshotFailures.Add(1)
		return noop, fmt.Errorf("save version index: %w", err)
	}
	s.deleteBlobKeys(del)
	if undo.addedID == "" && !undo.hasPromoted {
		return noop, nil
	}
	fileVersionCounters.snapshots.Add(1)
	return func() { s.undoSnapshot(fileID, undo) }, nil
}

type snapshotUndo struct {
	addedID     string
	promoted    FileVersionEntry // the baseline before promotion
	hasPromoted bool
}

func (f *versionedFile) indexWithID(id string) int {
	for i := range f.Versions {
		if f.Versions[i].ID == id {
			return i
		}
	}
	return -1
}

// undoSnapshot reverts a snapshot whose write did not happen.
func (s *FileVersionStore) undoSnapshot(fileID string, u snapshotUndo) {
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return
	}
	f, ok := s.idx.Files[fileID]
	if !ok {
		s.mu.Unlock()
		return
	}
	var removed []string
	if u.addedID != "" {
		if i := f.indexWithID(u.addedID); i >= 0 {
			removed = append(removed, blobKeyOf(fileID, f.Versions[i]))
			f.Versions = append(f.Versions[:i], f.Versions[i+1:]...)
		}
	}
	if u.hasPromoted {
		if i := f.indexWithID(u.promoted.ID); i >= 0 {
			f.Versions[i] = u.promoted
		}
	}
	if len(f.Versions) == 0 {
		delete(s.idx.Files, fileID)
	}
	del, err := s.finishLocked(removed)
	s.mu.Unlock()
	if err != nil {
		fileVersionCounters.pruneFailures.Add(1)
		return
	}
	s.deleteBlobKeys(del)
}

// --- watcher capture -------------------------------------------------------

// CaptureExternal stores the current content of realPath as a baseline after
// an out-of-band write (SMB). It returns true when a new baseline was stored.
func (s *FileVersionStore) CaptureExternal(realPath, actor string) (bool, error) {
	ok, err := s.captureExternal(realPath, actor)
	if ferr := s.flushCaptures(); err == nil {
		err = ferr
	}
	return ok, err
}

// captureBatch captures several paths and saves the index once.
func (s *FileVersionStore) captureBatch(paths []string, actor string) {
	for _, p := range paths {
		if _, err := s.captureExternal(p, actor); err != nil {
			fileVersionCounters.snapshotFailures.Add(1)
			LogWarn("File version capture failed", "error", err.Error())
		}
	}
	if err := s.flushCaptures(); err != nil {
		fileVersionCounters.snapshotFailures.Add(1)
		LogError("File version capture save failed", err)
	}
}

// flushCaptures saves batched capture changes and deletes blobs they released.
func (s *FileVersionStore) flushCaptures() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.dirty {
		if err := s.commitLocked(); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	del := s.unreferencedLocked(s.pendingDelete)
	s.pendingDelete = nil
	s.mu.Unlock()
	s.deleteBlobKeys(del)
	return nil
}

func (s *FileVersionStore) captureExternal(realPath, actor string) (bool, error) {
	if s == nil || !s.cfg.Enabled || !s.cfg.CaptureExternal {
		return false, nil
	}
	clean := filepath.Clean(realPath)
	rel := s.relPath(clean)
	if rel == "" || !versionableRel(rel) {
		return false, nil
	}
	unlock := LockCompletionPath(clean)
	defer unlock()

	info, err := os.Lstat(clean)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	if (s.cfg.CaptureMaxBytes > 0 && info.Size() > s.cfg.CaptureMaxBytes) ||
		(s.cfg.CaptureBaselineBytes > 0 && info.Size() > s.cfg.CaptureBaselineBytes) {
		fileVersionCounters.snapshotsSkipped.Add(1)
		return false, nil
	}
	if versionSelfWrites.matches(clean, info) {
		return false, nil
	}
	size, mtime := info.Size(), info.ModTime().UnixNano()

	// Unchanged since the last capture (duplicate events, API rename).
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return false, err
	}
	if _, f := s.findByRelLocked(rel); f != nil && f.missingSince.IsZero() {
		if bi := f.baselineIndex(); bi >= 0 && f.Versions[bi].Size == size && f.Versions[bi].SrcModTime == mtime {
			s.mu.Unlock()
			return false, nil
		}
	}
	s.mu.Unlock()

	s.ensureHashes(rel, size)
	tmpName, _, hash, err := s.stageBlob(clean)
	if err != nil {
		return false, err
	}
	defer os.Remove(tmpName) // no-op after placeBlob
	if after, err := os.Lstat(clean); err != nil || after.Size() != size || after.ModTime().UnixNano() != mtime {
		return false, nil // changed while copying; the next event captures it
	}
	s.rememberHash(clean, size, mtime, hash)

	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return false, err
	}
	var removed []string
	fileID, f := s.liveIdentityLocked(rel, &removed)
	if f == nil {
		fileID, f = s.relocateByHashLocked(rel, hash, now)
	}
	if f == nil {
		fileID = newVersionToken(12)
		f = &versionedFile{Path: rel}
		s.idx.Files[fileID] = f
	}
	f.missingSince = time.Time{}

	if bi := f.baselineIndex(); bi >= 0 {
		if f.Versions[bi].Hash == hash {
			f.Versions[bi].Size = size
			f.Versions[bi].SrcModTime = mtime
			s.dirty = true
			s.pendingDelete = append(s.pendingDelete, removed...)
			return false, nil
		}
		// The file changed: the old baseline is now a previous version.
		removed = append(removed, s.retireBaselineLocked(fileID, f, now, actor)...)
	}
	entry := FileVersionEntry{
		ID: newVersionID(now), CreatedAt: now, Size: size, CreatedBy: actor,
		Hash: hash, Baseline: true, SrcModTime: mtime,
	}
	if si := f.indexWithHash(hash); si >= 0 {
		entry.Blob = blobKeyOf(fileID, f.Versions[si])
	} else if err := s.placeBlob(tmpName, fileID, entry.ID); err != nil {
		if len(f.Versions) == 0 {
			delete(s.idx.Files, fileID)
		}
		s.dirty = true
		s.pendingDelete = append(s.pendingDelete, removed...)
		return false, err
	}
	f.Versions = append(f.Versions, entry)
	removed = append(removed, s.applyRetentionLocked(versionOwnerForRel(rel), fileID, entry.ID, now)...)
	s.dirty = true
	s.pendingDelete = append(s.pendingDelete, removed...)
	fileVersionCounters.snapshots.Add(1)
	return true, nil
}

// relocateByHashLocked moves the history of a file of the same owner that
// disappeared within fileVersionRelocateWindow and whose baseline has the
// given hash to rel (an SMB rename or move). Ambiguous matches are ignored.
func (s *FileVersionStore) relocateByHashLocked(rel, hash string, now time.Time) (string, *versionedFile) {
	owner := versionOwnerForRel(rel)
	if owner == "" || hash == "" {
		return "", nil
	}
	match := ""
	for id, f := range s.idx.Files {
		if f.Path == rel || versionOwnerForRel(f.Path) != owner {
			continue
		}
		bi := f.baselineIndex()
		if bi < 0 || f.Versions[bi].Hash != hash {
			continue
		}
		if !f.missingSince.IsZero() {
			if now.Sub(f.missingSince) > fileVersionRelocateWindow {
				continue
			}
		} else if _, err := os.Lstat(s.realPathForRel(f.Path)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if match != "" {
			return "", nil
		}
		match = id
	}
	if match == "" {
		return "", nil
	}
	f := s.idx.Files[match]
	f.Path = rel
	f.missingSince = time.Time{}
	return match, f
}

// MarkMissing records that history at or below realPath lost its file (a
// delete or rename seen by the watcher). The history is kept for the GC and
// for relocateByHashLocked, but a new file at the same path will not inherit
// it.
func (s *FileVersionStore) MarkMissing(realPath string) {
	if s == nil {
		return
	}
	rel := s.relPath(realPath)
	if rel == "" {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return
	}
	for _, f := range s.idx.Files {
		if !relHasPrefix(f.Path, rel) || !f.missingSince.IsZero() {
			continue
		}
		if _, err := os.Lstat(s.realPathForRel(f.Path)); errors.Is(err, os.ErrNotExist) {
			f.missingSince = now
		}
	}
}

// --- retention ---------------------------------------------------------------

// applyRetentionLocked enforces age, per-file count, owner quota and baseline
// budget. The entry identified by keepFile/keepVersion is never removed.
// Returns blob keys to check for deletion once the index is committed.
func (s *FileVersionStore) applyRetentionLocked(owner, keepFile, keepVersion string, now time.Time) []string {
	var removed []string
	keep := func(fid string, v FileVersionEntry) bool { return fid == keepFile && v.ID == keepVersion }

	for fid, f := range s.idx.Files {
		if owner != "" && versionOwnerForRel(f.Path) != owner {
			continue
		}
		sort.SliceStable(f.Versions, func(i, j int) bool { return f.Versions[i].CreatedAt.Before(f.Versions[j].CreatedAt) })
		kept := f.Versions[:0]
		realCount := 0
		for _, v := range f.Versions {
			// Baselines stand for the current content; they are bounded by the
			// baseline budget instead of the age limit.
			if !v.Baseline && s.cfg.RetentionDays > 0 && now.Sub(v.CreatedAt) > time.Duration(s.cfg.RetentionDays)*24*time.Hour && !keep(fid, v) {
				removed = append(removed, blobKeyOf(fid, v))
				continue
			}
			if !v.Baseline {
				realCount++
			}
			kept = append(kept, v)
		}
		f.Versions = kept
		for s.cfg.MaxPerFile > 0 && realCount > s.cfg.MaxPerFile {
			oldest := -1
			for i := range f.Versions {
				if !f.Versions[i].Baseline {
					oldest = i
					break
				}
			}
			if oldest < 0 || keep(fid, f.Versions[oldest]) {
				break
			}
			removed = append(removed, blobKeyOf(fid, f.Versions[oldest]))
			f.Versions = append(f.Versions[:oldest], f.Versions[oldest+1:]...)
			realCount--
		}
	}

	owners := map[string]bool{}
	if owner != "" {
		owners[owner] = true
	} else {
		for _, f := range s.idx.Files {
			owners[versionOwnerForRel(f.Path)] = true
		}
	}
	for o := range owners {
		if o == "" {
			continue
		}
		if s.cfg.OwnerQuotaBytes > 0 {
			removed = append(removed, s.enforceOwnerQuotaLocked(o, keepFile, keepVersion)...)
		}
		if s.cfg.CaptureBaselineBytes > 0 {
			removed = append(removed, s.enforceBaselineBudgetLocked(o, keepFile, keepVersion)...)
		}
	}

	for fid, f := range s.idx.Files {
		if len(f.Versions) == 0 {
			delete(s.idx.Files, fid)
		}
	}
	return removed
}

type versionRef struct {
	fid string
	v   FileVersionEntry
	key string
}

func (s *FileVersionStore) dropRefsLocked(drop map[[2]string]bool) {
	if len(drop) == 0 {
		return
	}
	for fid, f := range s.idx.Files {
		kept := f.Versions[:0]
		for _, v := range f.Versions {
			if !drop[[2]string{fid, v.ID}] {
				kept = append(kept, v)
			}
		}
		f.Versions = kept
	}
}

// enforceOwnerQuotaLocked removes the oldest previous versions of owner until
// the bytes of the blobs they reference fit the owner quota. Baselines are
// neither counted nor removed here.
func (s *FileVersionStore) enforceOwnerQuotaLocked(owner, keepFile, keepVersion string) []string {
	var cands []versionRef
	refs := map[string]int{}
	sizes := map[string]int64{}
	for fid, f := range s.idx.Files {
		if versionOwnerForRel(f.Path) != owner {
			continue
		}
		for _, v := range f.Versions {
			if v.Baseline {
				continue
			}
			k := blobKeyOf(fid, v)
			refs[k]++
			sizes[k] = v.Size
			cands = append(cands, versionRef{fid, v, k})
		}
	}
	var total int64
	for k := range refs {
		total += sizes[k]
	}
	if total <= s.cfg.OwnerQuotaBytes {
		return nil
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].v.CreatedAt.Before(cands[j].v.CreatedAt) })
	drop := map[[2]string]bool{}
	var removed []string
	for _, c := range cands {
		if total <= s.cfg.OwnerQuotaBytes {
			break
		}
		if c.fid == keepFile && c.v.ID == keepVersion {
			continue
		}
		drop[[2]string{c.fid, c.v.ID}] = true
		removed = append(removed, c.key)
		if refs[c.key]--; refs[c.key] == 0 {
			total -= sizes[c.key]
		}
	}
	s.dropRefsLocked(drop)
	return removed
}

// enforceBaselineBudgetLocked removes the oldest baselines of owner until the
// blobs referenced only by baselines fit CaptureBaselineBytes. Previous
// versions are never removed here, and a baseline sharing its blob with a
// previous version costs nothing and is kept.
func (s *FileVersionStore) enforceBaselineBudgetLocked(owner, keepFile, keepVersion string) []string {
	realKeys := map[string]bool{}
	var cands []versionRef
	for fid, f := range s.idx.Files {
		if versionOwnerForRel(f.Path) != owner {
			continue
		}
		for _, v := range f.Versions {
			if v.Baseline {
				cands = append(cands, versionRef{fid, v, blobKeyOf(fid, v)})
			} else {
				realKeys[blobKeyOf(fid, v)] = true
			}
		}
	}
	refs := map[string]int{}
	sizes := map[string]int64{}
	var total int64
	for _, c := range cands {
		if realKeys[c.key] {
			continue
		}
		if refs[c.key] == 0 {
			total += c.v.Size
		}
		refs[c.key]++
		sizes[c.key] = c.v.Size
	}
	if total <= s.cfg.CaptureBaselineBytes {
		return nil
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].v.CreatedAt.Before(cands[j].v.CreatedAt) })
	drop := map[[2]string]bool{}
	var removed []string
	for _, c := range cands {
		if total <= s.cfg.CaptureBaselineBytes {
			break
		}
		if realKeys[c.key] || (c.fid == keepFile && c.v.ID == keepVersion) {
			continue
		}
		drop[[2]string{c.fid, c.v.ID}] = true
		removed = append(removed, c.key)
		if refs[c.key]--; refs[c.key] == 0 {
			total -= sizes[c.key]
		}
	}
	s.dropRefsLocked(drop)
	return removed
}

// --- identity --------------------------------------------------------------

// Relocate rewrites history paths from oldReal (file or folder) to newReal.
// History already registered at newReal is dropped only when something
// actually moves onto it. If newReal is outside the data root the history is
// removed because it can no longer be reached.
func (s *FileVersionStore) Relocate(oldReal, newReal string) error {
	oldRel := s.relPath(oldReal)
	if oldRel == "" {
		return nil
	}
	newRel := s.relPath(newReal)

	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	var moving []string
	for id, f := range s.idx.Files {
		if relHasPrefix(f.Path, oldRel) {
			moving = append(moving, id)
		}
	}
	if len(moving) == 0 {
		s.mu.Unlock()
		return nil
	}
	movingSet := map[string]bool{}
	for _, id := range moving {
		movingSet[id] = true
	}
	var removed []string
	dropFile := func(id string) {
		for _, v := range s.idx.Files[id].Versions {
			removed = append(removed, blobKeyOf(id, v))
		}
		delete(s.idx.Files, id)
	}
	if newRel == "" {
		for _, id := range moving {
			dropFile(id)
		}
	} else {
		for id, f := range s.idx.Files {
			if !movingSet[id] && relHasPrefix(f.Path, newRel) {
				dropFile(id)
			}
		}
		for _, id := range moving {
			f := s.idx.Files[id]
			f.Path = newRel + strings.TrimPrefix(f.Path, oldRel)
			f.missingSince = time.Time{}
		}
		// Moving into another owner's area counts against that owner's quota.
		if owner := versionOwnerForRel(newRel); owner != "" && owner != versionOwnerForRel(oldRel) {
			removed = append(removed, s.applyRetentionLocked(owner, "", "", s.now())...)
		}
	}
	del, err := s.finishLocked(removed)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.deleteBlobKeys(del)
	return nil
}

// Forget removes all history at or below realPath.
func (s *FileVersionStore) Forget(realPath string) error {
	rel := s.relPath(realPath)
	if rel == "" {
		return nil
	}
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	var removed []string
	found := false
	for id, f := range s.idx.Files {
		if relHasPrefix(f.Path, rel) {
			found = true
			for _, v := range f.Versions {
				removed = append(removed, blobKeyOf(id, v))
			}
			delete(s.idx.Files, id)
		}
	}
	if !found {
		s.mu.Unlock()
		return nil
	}
	del, err := s.finishLocked(removed)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.deleteBlobKeys(del)
	return nil
}

// --- read / restore --------------------------------------------------------

// List returns the restorable versions of realPath, newest first. Baselines
// and versions whose content equals the current file are hidden.
func (s *FileVersionStore) List(realPath string) ([]FileVersionEntry, error) {
	rel := s.relPath(realPath)
	if rel == "" {
		return []FileVersionEntry{}, nil
	}
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	_, f := s.findByRelLocked(rel)
	out := []FileVersionEntry{}
	if f == nil {
		s.mu.Unlock()
		return out, nil
	}
	cutoff := time.Time{}
	if s.cfg.RetentionDays > 0 {
		cutoff = s.now().Add(-time.Duration(s.cfg.RetentionDays) * 24 * time.Hour)
	}
	for _, v := range f.Versions {
		if v.Baseline {
			continue
		}
		if !cutoff.IsZero() && v.CreatedAt.Before(cutoff) {
			continue // expired; removed by the next retention pass
		}
		out = append(out, v)
	}
	s.mu.Unlock()

	if curHash, curSize, ok := s.comparableCurrentHash(realPath, rel, out); ok {
		hashes := s.entryHashes(rel)
		kept := out[:0]
		for _, v := range out {
			if v.Size == curSize && hashes[v.ID] == curHash {
				continue
			}
			kept = append(kept, v)
		}
		out = kept
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// comparableCurrentHash returns the current file's hash when some entry has
// the same size (otherwise nothing can be identical) and the file is within
// the capture size limit.
func (s *FileVersionStore) comparableCurrentHash(realPath, rel string, entries []FileVersionEntry) (string, int64, bool) {
	info, err := os.Lstat(realPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", 0, false
	}
	if s.cfg.CaptureMaxBytes > 0 && info.Size() > s.cfg.CaptureMaxBytes {
		return "", 0, false
	}
	same := false
	for _, v := range entries {
		if v.Size == info.Size() {
			same = true
			break
		}
	}
	if !same {
		return "", 0, false
	}
	s.ensureHashes(rel, info.Size())
	h, err := s.currentHash(realPath, info)
	if err != nil {
		return "", 0, false
	}
	return h, info.Size(), true
}

func (s *FileVersionStore) entryHashes(rel string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	if err := s.loadLocked(); err != nil {
		return out
	}
	if _, f := s.findByRelLocked(rel); f != nil {
		for _, v := range f.Versions {
			out[v.ID] = v.Hash
		}
	}
	return out
}

// Restore replaces realPath with the given version. The current content is
// first preserved as a new version. On any failure the current file and the
// existing history are left as they were. Baselines and versions identical to
// the current content are rejected with ErrFileVersionNotFound.
func (s *FileVersionStore) Restore(realPath, versionID, actor string) error {
	if !validVersionID(versionID) {
		return ErrFileVersionNotFound
	}
	rel := s.relPath(realPath)
	if rel == "" {
		return ErrFileVersionNotFound
	}

	unlock := LockCompletionPath(filepath.Clean(realPath))
	defer unlock()

	info, err := os.Lstat(realPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrFileVersionNotFound
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrFileVersionNotFound
	}

	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	fileID, f := s.findByRelLocked(rel)
	var version FileVersionEntry
	found := false
	if f != nil && f.missingSince.IsZero() {
		if i := f.indexWithID(versionID); i >= 0 && !f.Versions[i].Baseline {
			version = f.Versions[i]
			found = true
		}
	}
	s.mu.Unlock()
	if !found {
		return ErrFileVersionNotFound
	}
	if version.Size == info.Size() {
		if version.Hash == "" {
			s.ensureHashes(rel, info.Size())
			version.Hash = s.entryHashes(rel)[versionID]
		}
		if cur, err := s.currentHash(realPath, info); err == nil && cur != "" && cur == version.Hash {
			return ErrFileVersionNotFound // identical to the current file
		}
	}

	// Stage the restored bytes next to the target before snapshotting, so
	// retention triggered by the snapshot cannot remove the source version.
	blobPath, ok := s.blobPathForKey(blobKeyOf(fileID, version))
	if !ok {
		return ErrFileVersionNotFound
	}
	src, err := os.Open(blobPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrFileVersionNotFound
		}
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(realPath), ".fh-restore-*")
	if err != nil {
		src.Close()
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	_, err = io.Copy(tmp, src)
	src.Close()
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if perm := info.Mode().Perm(); perm != 0 {
		_ = os.Chmod(tmpName, perm)
	}
	copyFileOwner(tmpName, info)

	rollback, err := s.snapshotLocked(realPath, actor)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpName, realPath); err != nil {
		rollback()
		return err
	}
	MarkVersionSelfWrite(realPath)
	return nil
}

// --- retention / GC --------------------------------------------------------

// RunRetention applies age, count, quota and baseline limits to every owner,
// removes history whose file has been missing for two consecutive passes
// (covers deletes made outside the web/WebDAV paths, e.g. over SMB) and
// deletes blob files that no entry references.
func (s *FileVersionStore) RunRetention(now time.Time) error {
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	var removed []string
	for id, f := range s.idx.Files {
		if _, err := os.Lstat(s.realPathForRel(f.Path)); errors.Is(err, os.ErrNotExist) {
			if f.missingSince.IsZero() {
				f.missingSince = now
				continue
			}
			for _, v := range f.Versions {
				removed = append(removed, blobKeyOf(id, v))
			}
			delete(s.idx.Files, id)
			continue
		}
		f.missingSince = time.Time{}
	}
	removed = append(removed, s.applyRetentionLocked("", "", "", now)...)
	var del []string
	if len(removed) > 0 || s.dirty {
		var err error
		del, err = s.finishLocked(append(removed, s.pendingDelete...))
		if err != nil {
			s.mu.Unlock()
			return err
		}
		s.pendingDelete = nil
	}
	refs := map[string]bool{}
	for fid, f := range s.idx.Files {
		for _, v := range f.Versions {
			refs[blobKeyOf(fid, v)] = true
		}
	}
	for _, k := range s.pendingDelete {
		refs[k] = true // released by a capture batch that is not saved yet
	}
	s.mu.Unlock()
	s.deleteBlobKeys(del)
	s.sweepOrphanBlobs(refs, now)
	return nil
}

// sweepOrphanBlobs deletes blob files older than fileVersionOrphanGrace that
// no entry references (left behind by a crash or a failed index save).
func (s *FileVersionStore) sweepOrphanBlobs(refs map[string]bool, now time.Time) {
	root := s.blobsRoot()
	dirs, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := now.Add(-fileVersionOrphanGrace)
	old := func(e os.DirEntry) bool {
		info, err := e.Info()
		return err == nil && info.ModTime().Before(cutoff)
	}
	for _, d := range dirs {
		p := filepath.Join(root, d.Name())
		if !d.IsDir() {
			if strings.HasSuffix(d.Name(), ".tmp") && old(d) {
				_ = os.Remove(p)
			}
			continue
		}
		files, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || refs[d.Name()+"/"+f.Name()] || !old(f) {
				continue
			}
			if err := os.Remove(filepath.Join(p, f.Name())); err == nil {
				fileVersionCounters.pruned.Add(1)
			}
		}
		_ = os.Remove(p) // only when empty
	}
}

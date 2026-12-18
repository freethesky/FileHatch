package handlers

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Self-write marks let the watcher-based capture (out-of-band writers such as
// SMB) skip filesystem events caused by the API itself.
//
//   - A file mark records (path, size, mtime) right after an API write. The
//     watcher skips the file only while it still has exactly that size and
//     mtime, so a later SMB write to the same path is still captured.
//   - A directory mark (MarkVersionSelfWrite on a directory, e.g. after a
//     folder move) covers every file below it whose mtime is not newer than
//     the mark. The watcher scans a newly added directory, so without this
//     every moved or extracted child would become a baseline copy.
//   - beginVersionSelfWrite covers a long-running API copy: files below the
//     destination are skipped while the copy runs, then the mark turns into a
//     normal directory mark.
//
// Marks are in memory only and expire after selfWriteTTL.

const (
	selfWriteTTL          = 10 * time.Minute
	selfWriteSweepEntries = 4096
)

type selfWriteFileMark struct {
	size    int64
	mtime   time.Time
	expires time.Time
}

type selfWritePrefixMark struct {
	at      time.Time // files with mtime <= at are API writes
	active  int       // running operations started with beginVersionSelfWrite
	expires time.Time
}

type selfWriteSet struct {
	mu       sync.Mutex
	now      func() time.Time
	files    map[string]selfWriteFileMark
	prefixes map[string]*selfWritePrefixMark
	inserts  int
}

func newSelfWriteSet(now func() time.Time) *selfWriteSet {
	if now == nil {
		now = time.Now
	}
	return &selfWriteSet{
		now:      now,
		files:    map[string]selfWriteFileMark{},
		prefixes: map[string]*selfWritePrefixMark{},
	}
}

var versionSelfWrites = newSelfWriteSet(nil)

// MarkVersionSelfWrite records that the API itself has just finished writing
// realPath, so the watcher-based capture for out-of-band writers (SMB) can
// skip the resulting filesystem events instead of storing a duplicate copy.
// Call it after the final write or rename succeeded, preferably while still
// holding LockCompletionPath(realPath). A directory marks everything below it.
func MarkVersionSelfWrite(realPath string) {
	versionSelfWrites.mark(realPath)
}

// beginVersionSelfWrite marks realPath (file or directory) as being written by
// a long-running API operation. The returned function must be called once the
// operation finished (successfully or not).
func beginVersionSelfWrite(realPath string) func() {
	return versionSelfWrites.begin(realPath)
}

func (s *selfWriteSet) mark(realPath string) {
	if realPath == "" {
		return
	}
	clean := filepath.Clean(realPath)
	info, err := os.Lstat(clean)
	if err != nil {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case info.Mode().IsRegular():
		s.files[clean] = selfWriteFileMark{size: info.Size(), mtime: info.ModTime(), expires: now.Add(selfWriteTTL)}
	case info.IsDir():
		p := s.prefixes[clean]
		if p == nil {
			p = &selfWritePrefixMark{}
			s.prefixes[clean] = p
		}
		p.at = now
		p.expires = now.Add(selfWriteTTL)
	default:
		return
	}
	s.inserts++
	if s.inserts >= selfWriteSweepEntries {
		s.sweepLocked(now)
	}
}

func (s *selfWriteSet) begin(realPath string) func() {
	if realPath == "" {
		return func() {}
	}
	clean := filepath.Clean(realPath)
	s.mu.Lock()
	p := s.prefixes[clean]
	if p == nil {
		p = &selfWritePrefixMark{}
		s.prefixes[clean] = p
	}
	p.active++
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			now := s.now()
			s.mu.Lock()
			if p := s.prefixes[clean]; p != nil {
				if p.active > 0 {
					p.active--
				}
				p.at = now
				p.expires = now.Add(selfWriteTTL)
			}
			s.mu.Unlock()
			// A single-file destination also gets an exact file mark.
			s.mark(clean)
		})
	}
}

func (s *selfWriteSet) sweepLocked(now time.Time) {
	s.inserts = 0
	for k, m := range s.files {
		if now.After(m.expires) {
			delete(s.files, k)
		}
	}
	for k, p := range s.prefixes {
		if p.active == 0 && now.After(p.expires) {
			delete(s.prefixes, k)
		}
	}
}

// matches reports whether the file at realPath with the given state was
// written by the API (and has not changed since).
func (s *selfWriteSet) matches(realPath string, info os.FileInfo) bool {
	if info == nil {
		return false
	}
	clean := filepath.Clean(realPath)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.files[clean]; ok {
		if now.After(m.expires) {
			delete(s.files, clean)
		} else if m.size == info.Size() && m.mtime.Equal(info.ModTime()) {
			return true
		}
	}
	for dir := clean; ; {
		if p, ok := s.prefixes[dir]; ok {
			if p.active > 0 {
				return true
			}
			if !now.After(p.expires) && !info.ModTime().After(p.at) {
				return true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

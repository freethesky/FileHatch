package handlers

import (
	"bufio"
	"database/sql"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// SMBClientCache caches SMB client connections
type SMBClientCache struct {
	mu        sync.RWMutex
	clients   map[string]string // username -> IP
	lastFetch time.Time
	cacheTTL  time.Duration
}

var smbClientCache = &SMBClientCache{
	clients:  make(map[string]string),
	cacheTTL: 5 * time.Second, // Refresh cache every 5 seconds
}

// GetSMBClientIP returns the IP address for an SMB client by username
func GetSMBClientIP(username string) string {
	smbClientCache.mu.RLock()
	needsRefresh := time.Since(smbClientCache.lastFetch) > smbClientCache.cacheTTL
	if !needsRefresh {
		ip := smbClientCache.clients[username]
		smbClientCache.mu.RUnlock()
		return ip
	}
	smbClientCache.mu.RUnlock()

	// Refresh cache
	smbClientCache.mu.Lock()
	defer smbClientCache.mu.Unlock()

	// Double-check after acquiring write lock
	if time.Since(smbClientCache.lastFetch) <= smbClientCache.cacheTTL {
		return smbClientCache.clients[username]
	}

	// Run smbstatus to get current connections
	cmd := exec.Command("docker", "exec", "fh-samba", "smbstatus", "-b")
	output, err := cmd.Output()
	if err != nil {
		log.Printf("[SMB] Failed to get smbstatus: %v", err)
		return ""
	}

	// Parse smbstatus output
	// Format: PID  Username  Group  Machine  Protocol  Encryption  Signing
	// Example: 234  admin  admin  172.28.128.1 (ipv4:172.28.128.1:58046)  SMB3_11  -  AES-128-CMAC
	smbClientCache.clients = make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	ipPattern := regexp.MustCompile(`(\d+\.\d+\.\d+\.\d+)`)

	for scanner.Scan() {
		line := scanner.Text()
		// Skip header lines
		if strings.HasPrefix(line, "Samba") || strings.HasPrefix(line, "PID") || strings.HasPrefix(line, "---") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) >= 4 {
			user := fields[1]
			machineField := fields[3]
			if matches := ipPattern.FindStringSubmatch(machineField); len(matches) > 0 {
				smbClientCache.clients[user] = matches[1]
			}
		}
	}

	smbClientCache.lastFetch = time.Now()
	return smbClientCache.clients[username]
}

// FileWatcher watches the data directory for changes
type FileWatcher struct {
	watcher  *fsnotify.Watcher
	dataRoot string
	db       *sql.DB

	// capture stores versions of files written outside the API (SMB); nil
	// when FILE_VERSIONS_ENABLED or FILE_VERSIONS_CAPTURE_EXTERNAL is false.
	capture *versionCapturer
}

// NewFileWatcher creates a new file watcher
func NewFileWatcher(dataRoot string, db *sql.DB) (*FileWatcher, error) {
	var capture *versionCapturer
	if store := fileVersionStoreFor(dataRoot); store != nil && store.cfg.Enabled && store.cfg.CaptureExternal {
		capture = newVersionCapturer(store, realCaptureClock{})
	}
	return newFileWatcherWithCapture(dataRoot, db, capture)
}

func newFileWatcherWithCapture(dataRoot string, db *sql.DB, capture *versionCapturer) (*FileWatcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	fw := &FileWatcher{
		watcher:  watcher,
		dataRoot: dataRoot,
		db:       db,
		capture:  capture,
	}

	return fw, nil
}

// watcherSkipDir reports directories that are never watched: trash, tus
// upload staging and the version history store (its blob writes would
// otherwise be broadcast and waste inotify watches).
func watcherSkipDir(path string) bool {
	switch filepath.Base(path) {
	case ".trash", ".uploads", fileVersionsDirName:
		return true
	}
	return strings.Contains(path, "/.trash") || strings.Contains(path, "/.uploads") ||
		strings.Contains(path, "/"+fileVersionsDirName)
}

// watcherSkipFile reports files ignored by the watcher (hidden and temporary
// files, including the API's restore and overwrite staging files).
func watcherSkipFile(path string) bool {
	base := filepath.Base(path)
	return strings.HasPrefix(base, ".") || strings.HasSuffix(base, ".tmp") ||
		strings.HasSuffix(base, ".filehatch-overwrite-backup")
}

// Start begins watching the data directory
func (fw *FileWatcher) Start() error {
	// Add all directories recursively
	err := filepath.Walk(fw.dataRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors
		}
		if info.IsDir() {
			if path != fw.dataRoot && watcherSkipDir(path) {
				return filepath.SkipDir
			}
			if err := fw.watcher.Add(path); err != nil {
				log.Printf("[Watcher] Failed to watch %s: %v", path, err)
			} else {
				log.Printf("[Watcher] Watching: %s", path)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if fw.capture != nil {
		go fw.capture.run()
	}

	// Start event loop
	go fw.eventLoop()

	log.Printf("[Watcher] Started watching %s", fw.dataRoot)
	return nil
}

// Stop stops the file watcher
func (fw *FileWatcher) Stop() error {
	if fw.capture != nil {
		fw.capture.close()
	}
	return fw.watcher.Close()
}

// watchNewDir adds a watch for a directory created after Start and scans it
// once: files and subdirectories created before the watch existed produce no
// event (mkdir -p a/b/c && write is faster than the event loop), so the scan
// adds the missing watches and feeds the files into the capture pipeline.
func (fw *FileWatcher) watchNewDir(dir string) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if watcherSkipDir(path) {
				return filepath.SkipDir
			}
			if err := fw.watcher.Add(path); err != nil {
				log.Printf("[Watcher] Failed to watch %s: %v", path, err)
			}
			return nil
		}
		if fw.capture != nil && d.Type().IsRegular() && !watcherSkipFile(path) {
			fw.capture.notify(path)
		}
		return nil
	})
}

// debounceEntry stores debounce info for a path
type debounceEntry struct {
	lastTime  time.Time
	lastEvent string
}

func (fw *FileWatcher) eventLoop() {
	// Debounce map to avoid duplicate events
	debounce := make(map[string]*debounceEntry)
	debounceMu := &sync.Mutex{}         // Protect debounce map
	debounceInterval := 2 * time.Second // Longer interval to catch related events

	// Cleanup old entries every 30 seconds to prevent memory leak
	cleanupTicker := time.NewTicker(30 * time.Second)
	defer cleanupTicker.Stop()

	// Cleanup function removes entries older than 1 minute
	cleanupDebounce := func() {
		debounceMu.Lock()
		defer debounceMu.Unlock()
		cutoff := time.Now().Add(-1 * time.Minute)
		for path, entry := range debounce {
			if entry.lastTime.Before(cutoff) {
				delete(debounce, path)
			}
		}
	}

	for {
		select {
		case <-cleanupTicker.C:
			cleanupDebounce()

		case event, ok := <-fw.watcher.Events:
			if !ok {
				return
			}

			// Skip .trash, .uploads and version store events
			if strings.Contains(event.Name, "/.trash") || strings.Contains(event.Name, "/.uploads") ||
				strings.Contains(event.Name, "/"+fileVersionsDirName) {
				continue
			}

			// Skip temporary files and hidden files
			baseName := filepath.Base(event.Name)
			if strings.HasPrefix(baseName, ".") || strings.HasSuffix(baseName, ".tmp") {
				continue
			}
			captureFile := fw.capture != nil && !watcherSkipFile(event.Name)

			now := time.Now()

			// Convert filesystem path to virtual path
			virtualPath := fw.toVirtualPath(event.Name)
			if virtualPath == "" {
				continue
			}

			// Determine event type
			var eventType string
			var auditEventType string
			switch {
			case event.Op&fsnotify.Create == fsnotify.Create:
				eventType = "create"
				auditEventType = EventSMBCreate
				// If a new directory is created, watch it and scan what was
				// created inside it before the watch existed.
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					captureFile = false
					fw.watchNewDir(event.Name)
				}
			case event.Op&fsnotify.Write == fsnotify.Write:
				eventType = "write"
				auditEventType = EventSMBModify
			case event.Op&fsnotify.Remove == fsnotify.Remove:
				eventType = "remove"
				auditEventType = EventSMBDelete
			case event.Op&fsnotify.Rename == fsnotify.Rename:
				eventType = "rename"
				auditEventType = EventSMBRename
			default:
				continue
			}

			// Version capture has its own per-path trailing debounce, so it
			// sees every event, including ones the broadcast debounce drops.
			// Remove and rename are resolved when the path is quiet: a path
			// that is gone marks its history missing, a path that exists again
			// (safe-save by rename) is captured as a modification.
			if captureFile {
				fw.capture.notify(event.Name)
			}

			// Smart debounce logic:
			// 1. Skip WRITE events if we recently saw CREATE for same file
			// 2. Skip duplicate events of same type within debounce interval
			debounceMu.Lock()
			entry, exists := debounce[event.Name]
			shouldSkip := false
			if exists {
				timeSinceLastEvent := now.Sub(entry.lastTime)

				// Skip WRITE if we just saw CREATE (file is still being written)
				if eventType == "write" && entry.lastEvent == "create" && timeSinceLastEvent < debounceInterval {
					shouldSkip = true
				}

				// Skip duplicate same-type events within short interval
				if entry.lastEvent == eventType && timeSinceLastEvent < 500*time.Millisecond {
					shouldSkip = true
				}
			}

			// Update debounce entry
			debounce[event.Name] = &debounceEntry{
				lastTime:  now,
				lastEvent: eventType,
			}
			debounceMu.Unlock()

			if shouldSkip {
				continue
			}

			// Extract username from path for audit logging
			username := fw.extractUsername(event.Name)

			// Check if it's a directory
			isDir := false
			if info, err := os.Stat(event.Name); err == nil {
				isDir = info.IsDir()
			}

			// Broadcast the event for real-time UI updates
			changeEvent := FileChangeEvent{
				Type:      eventType,
				Path:      virtualPath,
				Name:      filepath.Base(event.Name),
				IsDir:     isDir,
				Timestamp: now.Unix(),
			}

			log.Printf("[Watcher] Event: %s %s (isDir: %v)", eventType, virtualPath, isDir)
			BroadcastFileChange(changeEvent)

			// SMB audit logging is now handled by vfs_full_audit (smb_audit_handler.go)
			// which provides accurate username and IP information
			_ = username       // Suppress unused variable warning
			_ = auditEventType // Suppress unused variable warning

		case err, ok := <-fw.watcher.Errors:
			if !ok {
				return
			}
			log.Printf("[Watcher] Error: %v", err)
		}
	}
}

// toVirtualPath converts a filesystem path to a virtual path
func (fw *FileWatcher) toVirtualPath(fsPath string) string {
	// Remove dataRoot prefix
	relPath := strings.TrimPrefix(fsPath, fw.dataRoot)
	if relPath == fsPath {
		return ""
	}

	// Clean the path
	relPath = filepath.Clean(relPath)
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}

	// Convert /users/{username}/... to /home/...
	// Convert /shared/... to /shared/...
	parts := strings.Split(strings.TrimPrefix(relPath, "/"), "/")
	if len(parts) >= 2 && parts[0] == "users" {
		// /users/{username}/... -> /home/...
		if len(parts) > 2 {
			return "/home/" + strings.Join(parts[2:], "/")
		}
		return "/home"
	} else if len(parts) >= 1 && parts[0] == "shared" {
		// /shared/... -> /shared/...
		return relPath
	}

	// For other paths, return as-is but this shouldn't happen in normal use
	return relPath
}

// extractUsername extracts username from filesystem path
func (fw *FileWatcher) extractUsername(fsPath string) string {
	relPath := strings.TrimPrefix(fsPath, fw.dataRoot)
	parts := strings.Split(strings.TrimPrefix(relPath, "/"), "/")

	// /users/{username}/... -> username
	if len(parts) >= 2 && parts[0] == "users" {
		return parts[1]
	}

	// For shared folder, we can't determine the user
	return ""
}

// --- version capture for out-of-band writes --------------------------------

const (
	// versionCaptureQuiet is the trailing debounce per path: capture starts
	// only after no event arrived for this long.
	versionCaptureQuiet = 2 * time.Second
	// versionCaptureStable is the interval of the stability check: size and
	// mtime must be unchanged across two checks this far apart.
	versionCaptureStable = time.Second
	versionCaptureBatch  = 64
	versionCaptureActor  = "smb"
)

// versionCaptureClock abstracts timers so tests drive the debounce
// deterministically.
type versionCaptureClock interface {
	AfterFunc(d time.Duration, f func()) versionCaptureTimer
}

type versionCaptureTimer interface {
	Stop() bool
}

type realCaptureClock struct{}

func (realCaptureClock) AfterFunc(d time.Duration, f func()) versionCaptureTimer {
	return time.AfterFunc(d, f)
}

type captureObs struct {
	size  int64
	mtime int64
}

type capturePending struct {
	gen   uint64
	timer versionCaptureTimer
	obs   *captureObs
}

// versionCapturer turns watcher events into version captures:
// event -> per-path trailing debounce -> stability check -> batched capture
// by one worker (FileVersionStore.captureBatch, which takes
// LockCompletionPath per file and skips API self-writes).
type versionCapturer struct {
	store  *FileVersionStore
	clock  versionCaptureClock
	quiet  time.Duration
	stable time.Duration
	actor  string

	mu       sync.Mutex
	gen      uint64
	pending  map[string]*capturePending
	ready    []string
	readySet map[string]bool

	wake     chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
}

func newVersionCapturer(store *FileVersionStore, clock versionCaptureClock) *versionCapturer {
	return &versionCapturer{
		store:    store,
		clock:    clock,
		quiet:    versionCaptureQuiet,
		stable:   versionCaptureStable,
		actor:    versionCaptureActor,
		pending:  map[string]*capturePending{},
		readySet: map[string]bool{},
		wake:     make(chan struct{}, 1),
		stop:     make(chan struct{}),
	}
}

// notify (re)starts the quiet timer of path.
func (c *versionCapturer) notify(path string) {
	path = filepath.Clean(path)
	if rel := c.store.relPath(path); rel == "" || !versionableRel(rel) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.stop:
		return
	default:
	}
	p := c.pending[path]
	if p == nil {
		p = &capturePending{}
		c.pending[path] = p
	} else if p.timer != nil {
		p.timer.Stop()
	}
	c.gen++
	p.gen = c.gen
	p.obs = nil
	gen := p.gen
	p.timer = c.clock.AfterFunc(c.quiet, func() { c.fire(path, gen) })
}

func (c *versionCapturer) current(path string, gen uint64) *capturePending {
	p := c.pending[path]
	if p == nil || p.gen != gen {
		return nil
	}
	return p
}

// fire runs when path was quiet (or for the second stability check).
func (c *versionCapturer) fire(path string, gen uint64) {
	c.mu.Lock()
	if c.current(path, gen) == nil {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	info, err := os.Lstat(path)

	c.mu.Lock()
	p := c.current(path, gen)
	if p == nil {
		c.mu.Unlock()
		return
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		delete(c.pending, path)
		c.mu.Unlock()
		c.store.MarkMissing(path)
		return
	case err != nil || !info.Mode().IsRegular():
		delete(c.pending, path)
		c.mu.Unlock()
		return
	}
	obs := captureObs{size: info.Size(), mtime: info.ModTime().UnixNano()}
	if p.obs != nil && *p.obs == obs {
		delete(c.pending, path)
		if !c.readySet[path] {
			c.readySet[path] = true
			c.ready = append(c.ready, path)
		}
		c.mu.Unlock()
		select {
		case c.wake <- struct{}{}:
		default:
		}
		return
	}
	p.obs = &obs
	p.timer = c.clock.AfterFunc(c.stable, func() { c.fire(path, gen) })
	c.mu.Unlock()
}

// processReady captures every stable path, in batches. Returns the number of
// paths processed.
func (c *versionCapturer) processReady() int {
	total := 0
	for {
		c.mu.Lock()
		n := len(c.ready)
		if n == 0 {
			c.mu.Unlock()
			return total
		}
		if n > versionCaptureBatch {
			n = versionCaptureBatch
		}
		batch := append([]string(nil), c.ready[:n]...)
		c.ready = c.ready[n:]
		for _, p := range batch {
			delete(c.readySet, p)
		}
		c.mu.Unlock()
		c.store.captureBatch(batch, c.actor)
		total += len(batch)
	}
}

func (c *versionCapturer) run() {
	for {
		select {
		case <-c.stop:
			return
		case <-c.wake:
			c.processReady()
		}
	}
}

func (c *versionCapturer) close() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		close(c.stop)
		for path, p := range c.pending {
			if p.timer != nil {
				p.timer.Stop()
			}
			delete(c.pending, path)
		}
		c.mu.Unlock()
	})
}

// pendingCount and readyPaths are used by tests.
func (c *versionCapturer) pendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

func (c *versionCapturer) hasPath(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	path = filepath.Clean(path)
	return c.pending[path] != nil || c.readySet[path]
}

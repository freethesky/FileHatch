package handlers

// S3 file versions.
//
// Before a user overwrite (S3Backend.WriteFile) or a user delete
// (S3Backend.Delete) of an existing object, the object is copied server-side
// to
//
//	<configured prefix>/.filehatch-versions/<relative key>/<UTC time>-<random id>
//
// The version area lives inside the storage's configured prefix, so an IAM
// policy limited to that prefix keeps working. Required permissions on
// <prefix>/.filehatch-versions/*: s3:GetObject, s3:PutObject, s3:DeleteObject
// and s3:ListBucket (with that prefix condition); CopyObject additionally needs
// s3:GetObject on the source key, which the storage already has.
//
// There is no separate index: a version is the object itself. Its ID is the
// last key segment, CreatedAt is parsed from the ID and Size comes from the
// object listing.
//
// Scope and known limits (documented in the plan, review items 25-29):
//   - Only user overwrite and user delete preserve versions. Rename/Move
//     (Copy + DeleteAll), folder delete and trash moves (DeleteAll) and Copy
//     onto an existing key do not create versions. Trash already keeps a local
//     copy of the deleted item.
//   - Versions do not follow a rename; history stays under the old key and is
//     pruned by count/age retention.
//   - Objects larger than 5 GiB (the CopyObject limit) are not preserved; the
//     write proceeds and s3VersionCounters.skippedTooLarge is incremented, the
//     same rule as the local quota skip.
//   - If the preserving copy fails for another reason, the write/delete is
//     refused, the same rule as local versions. Set FILE_VERSIONS_S3_ENABLED=
//     false when the IAM policy cannot be extended.
//   - Retention runs from StartFileVersionRetention and assumes a single API
//     instance per bucket/prefix: several instances would race on the same
//     version keys (harmless deletes of already-deleted keys, but duplicated
//     work and counters).
//   - The hidden prefix is filtered only at the root of each storage. If two
//     storages share a bucket and one storage's prefix is nested inside the
//     other's, the outer storage shows the inner storage's version folder as a
//     normal folder.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithy "github.com/aws/smithy-go"
)

const (
	// s3VersionsDirName is the reserved top-level folder inside a storage's
	// prefix that holds preserved object versions.
	s3VersionsDirName = ".filehatch-versions"
	// s3MaxCopyObjectSize is the largest object a single CopyObject accepts.
	s3MaxCopyObjectSize int64 = 5 * 1024 * 1024 * 1024
	// s3VersionTimeLayout is the time part of a version ID (UTC). It sorts
	// lexicographically in chronological order.
	s3VersionTimeLayout = "20060102T150405.000000000Z"
	s3VersionTimeLen    = len(s3VersionTimeLayout)
	s3VersionRandLen    = 16 // hex characters
)

var errS3ReservedPath = errors.New("path is reserved for file versions")

// s3VersionConfig controls S3 version preservation and retention.
type s3VersionConfig struct {
	Enabled       bool
	MaxPerFile    int // 0 = unlimited
	RetentionDays int // 0 = no age limit
}

// loadS3VersionConfigFromEnv reads FILE_VERSIONS_S3_ENABLED (default true) on
// top of the shared FILE_VERSIONS_ENABLED, FILE_VERSIONS_MAX_PER_FILE and
// FILE_VERSIONS_RETENTION_DAYS. The owner quota does not apply to S3.
func loadS3VersionConfigFromEnv() s3VersionConfig {
	base := LoadFileVersionConfigFromEnv()
	cfg := s3VersionConfig{
		Enabled:       base.Enabled,
		MaxPerFile:    base.MaxPerFile,
		RetentionDays: base.RetentionDays,
	}
	if v := strings.TrimSpace(os.Getenv("FILE_VERSIONS_S3_ENABLED")); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Enabled = cfg.Enabled && b
		} else {
			LogWarn("Ignoring invalid file version setting", "name", "FILE_VERSIONS_S3_ENABLED")
		}
	}
	return cfg
}

var s3VersionCounters struct {
	snapshots        atomic.Uint64
	snapshotFailures atomic.Uint64
	skippedTooLarge  atomic.Uint64
	restores         atomic.Uint64
	restoreFailures  atomic.Uint64
	pruned           atomic.Uint64
	pruneFailures    atomic.Uint64
}

// S3FileVersionMetrics is the read-only metrics contract for S3 versions.
// Process totals only; no bucket, user or file names.
type S3FileVersionMetrics struct {
	SnapshotsTotal        uint64
	SnapshotFailuresTotal uint64
	SkippedTooLargeTotal  uint64
	RestoresTotal         uint64
	RestoreFailuresTotal  uint64
	PrunedTotal           uint64
	PruneFailuresTotal    uint64
}

// S3FileVersionMetricsSnapshot returns current S3 version counters.
func S3FileVersionMetricsSnapshot() S3FileVersionMetrics {
	return S3FileVersionMetrics{
		SnapshotsTotal:        s3VersionCounters.snapshots.Load(),
		SnapshotFailuresTotal: s3VersionCounters.snapshotFailures.Load(),
		SkippedTooLargeTotal:  s3VersionCounters.skippedTooLarge.Load(),
		RestoresTotal:         s3VersionCounters.restores.Load(),
		RestoreFailuresTotal:  s3VersionCounters.restoreFailures.Load(),
		PrunedTotal:           s3VersionCounters.pruned.Load(),
		PruneFailuresTotal:    s3VersionCounters.pruneFailures.Load(),
	}
}

// --- reserved prefix -------------------------------------------------------

// isS3ReservedRelPath reports whether a user relative path points into the
// version area. Both the raw first segment and the cleaned first segment are
// checked.
func isS3ReservedRelPath(relPath string) bool {
	first := func(p string) string {
		p = strings.TrimLeft(p, "/")
		if i := strings.IndexByte(p, '/'); i >= 0 {
			return p[:i]
		}
		return p
	}
	if first(relPath) == s3VersionsDirName {
		return true
	}
	return first(path.Clean("/"+relPath)) == s3VersionsDirName
}

// versionsRoot is the key prefix (with trailing slash) of the version area.
func (b *S3Backend) versionsRoot() string {
	return b.rawKey("") + s3VersionsDirName + "/"
}

// isVersionKey reports whether an object key or common prefix lies inside the
// version area.
func (b *S3Backend) isVersionKey(key string) bool {
	return strings.HasPrefix(key, b.versionsRoot())
}

// hasVisibleChildren reports whether anything other than the version area
// exists under dirKey. With a "/" delimiter the version area collapses into a
// single common prefix, so two keys are enough.
func (b *S3Backend) hasVisibleChildren(ctx context.Context, dirKey string) (bool, error) {
	out, err := b.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:    aws.String(b.bucket),
		Prefix:    aws.String(dirKey),
		MaxKeys:   aws.Int32(2),
		Delimiter: aws.String("/"),
	})
	if err != nil {
		return false, err
	}
	for _, obj := range out.Contents {
		if obj.Key != nil && !b.isVersionKey(*obj.Key) {
			return true, nil
		}
	}
	for _, cp := range out.CommonPrefixes {
		if cp.Prefix != nil && !b.isVersionKey(*cp.Prefix) {
			return true, nil
		}
	}
	return false, nil
}

// --- version IDs -----------------------------------------------------------

func newS3VersionID(now time.Time) string {
	return now.UTC().Format(s3VersionTimeLayout) + "-" + newVersionToken(s3VersionRandLen/2)
}

// validS3VersionID checks the exact "<UTC time>-<16 hex>" format, so an ID can
// never contain "/" or ".." and always maps to one object key.
func validS3VersionID(id string) bool {
	if len(id) != s3VersionTimeLen+1+s3VersionRandLen || id[s3VersionTimeLen] != '-' {
		return false
	}
	if _, err := time.Parse(s3VersionTimeLayout, id[:s3VersionTimeLen]); err != nil {
		return false
	}
	for _, r := range id[s3VersionTimeLen+1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func s3VersionTime(id string) time.Time {
	t, err := time.Parse(s3VersionTimeLayout, id[:s3VersionTimeLen])
	if err != nil {
		return time.Time{}
	}
	return t
}

// versionDirForKey returns the version folder (with trailing slash) for a
// full object key.
func (b *S3Backend) versionDirForKey(key string) string {
	rel := strings.TrimPrefix(key, b.rawKey(""))
	return b.versionsRoot() + rel + "/"
}

func isS3NotFound(err error) bool {
	if err == nil {
		return false
	}
	var nf *types.NotFound
	var nsk *types.NoSuchKey
	if errors.As(err, &nf) || errors.As(err, &nsk) {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey":
			return true
		}
	}
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) && status.HTTPStatusCode() == 404 {
		return true
	}
	return false
}

// --- preservation ----------------------------------------------------------

// preserveVersion copies the existing object at key into the version area.
// It returns a rollback that removes the new version (used when the following
// write or delete fails). Missing objects, directory markers and objects over
// 5 GiB are skipped without error.
func (b *S3Backend) preserveVersion(ctx context.Context, key string) (func(), error) {
	noop := func() {}
	if !b.versions.Enabled || key == "" || strings.HasSuffix(key, "/") || b.isVersionKey(key) {
		return noop, nil
	}
	head, err := b.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isS3NotFound(err) {
			return noop, nil
		}
		s3VersionCounters.snapshotFailures.Add(1)
		return noop, fmt.Errorf("failed to check object before preserving version: %w", err)
	}
	if head.ContentLength != nil && *head.ContentLength > s3MaxCopyObjectSize {
		s3VersionCounters.skippedTooLarge.Add(1)
		return noop, nil
	}
	versionKey := b.versionDirForKey(key) + newS3VersionID(time.Now())
	if _, err := b.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(b.bucket),
		CopySource: aws.String(encodeCopySource(b.bucket, key)),
		Key:        aws.String(versionKey),
	}); err != nil {
		s3VersionCounters.snapshotFailures.Add(1)
		return noop, fmt.Errorf("failed to preserve file version: %w", err)
	}
	s3VersionCounters.snapshots.Add(1)
	return func() {
		// Use a fresh context: the request context may already be cancelled.
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = b.client.DeleteObject(cctx, &s3.DeleteObjectInput{
			Bucket: aws.String(b.bucket),
			Key:    aws.String(versionKey),
		})
	}, nil
}

// --- list / restore ----------------------------------------------------------

// ListVersions returns the preserved versions of relPath, newest first.
func (b *S3Backend) ListVersions(ctx context.Context, relPath string) ([]FileVersionResponse, error) {
	key, err := b.key(relPath)
	if err != nil {
		return nil, err
	}
	out := []FileVersionResponse{}
	if key == "" || strings.HasSuffix(key, "/") {
		return out, nil
	}
	dir := b.versionDirForKey(key)
	paginator := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{
		Bucket:    aws.String(b.bucket),
		Prefix:    aws.String(dir),
		Delimiter: aws.String("/"),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list file versions: %w", err)
		}
		for _, obj := range page.Contents {
			if obj.Key == nil {
				continue
			}
			id := strings.TrimPrefix(*obj.Key, dir)
			if !validS3VersionID(id) {
				continue
			}
			v := FileVersionResponse{ID: id, CreatedAt: s3VersionTime(id)}
			if obj.Size != nil {
				v.Size = *obj.Size
			}
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// RestoreVersion replaces relPath with the stored version id by server-side
// copy. The current object (if any) is preserved as a new version first.
func (b *S3Backend) RestoreVersion(ctx context.Context, relPath, id string) error {
	if !validS3VersionID(id) {
		return ErrFileVersionNotFound
	}
	key, err := b.key(relPath)
	if err != nil {
		return err
	}
	if key == "" || strings.HasSuffix(key, "/") {
		return ErrFileVersionNotFound
	}
	versionKey := b.versionDirForKey(key) + id
	if _, err := b.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(versionKey),
	}); err != nil {
		if isS3NotFound(err) {
			return ErrFileVersionNotFound
		}
		return fmt.Errorf("failed to check file version: %w", err)
	}
	rollback, err := b.preserveVersion(ctx, key)
	if err != nil {
		return err
	}
	if _, err := b.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(b.bucket),
		CopySource: aws.String(encodeCopySource(b.bucket, versionKey)),
		Key:        aws.String(key),
	}); err != nil {
		rollback()
		return fmt.Errorf("failed to restore file version: %w", err)
	}
	b.pruneVersionsForKey(ctx, key)
	return nil
}

// --- retention -------------------------------------------------------------

// selectS3VersionsToPrune returns the version IDs (from one file's version
// folder) to delete under count and age limits. Invalid IDs are ignored.
func selectS3VersionsToPrune(ids []string, cfg s3VersionConfig, now time.Time) []string {
	valid := make([]string, 0, len(ids))
	for _, id := range ids {
		if validS3VersionID(id) {
			valid = append(valid, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(valid))) // newest first
	var cutoff time.Time
	if cfg.RetentionDays > 0 {
		cutoff = now.Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour)
	}
	var prune []string
	for i, id := range valid {
		tooMany := cfg.MaxPerFile > 0 && i >= cfg.MaxPerFile
		tooOld := !cutoff.IsZero() && s3VersionTime(id).Before(cutoff)
		if tooMany || tooOld {
			prune = append(prune, id)
		}
	}
	return prune
}

// pruneVersionsForKey applies count/age retention to one file's versions
// right after a new version was stored (best effort; the periodic pass
// catches anything missed). The newest version is never selected.
func (b *S3Backend) pruneVersionsForKey(ctx context.Context, key string) {
	if !b.versions.Enabled || (b.versions.MaxPerFile == 0 && b.versions.RetentionDays == 0) {
		return
	}
	dir := b.versionDirForKey(key)
	var ids []string
	paginator := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{
		Bucket:    aws.String(b.bucket),
		Prefix:    aws.String(dir),
		Delimiter: aws.String("/"),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			s3VersionCounters.pruneFailures.Add(1)
			return
		}
		for _, obj := range page.Contents {
			if obj.Key != nil {
				ids = append(ids, strings.TrimPrefix(*obj.Key, dir))
			}
		}
	}
	prune := selectS3VersionsToPrune(ids, b.versions, time.Now())
	if len(prune) == 0 {
		return
	}
	objects := make([]types.ObjectIdentifier, 0, len(prune))
	for _, id := range prune {
		objects = append(objects, types.ObjectIdentifier{Key: aws.String(dir + id)})
	}
	_, _ = b.deleteVersionObjects(ctx, objects)
}

// deleteVersionObjects deletes version objects in batches of 1000 and
// returns how many were deleted.
func (b *S3Backend) deleteVersionObjects(ctx context.Context, objects []types.ObjectIdentifier) (int, error) {
	deleted := 0
	for start := 0; start < len(objects); start += 1000 {
		end := start + 1000
		if end > len(objects) {
			end = len(objects)
		}
		out, err := b.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(b.bucket),
			Delete: &types.Delete{Objects: objects[start:end], Quiet: aws.Bool(true)},
		})
		if err != nil {
			s3VersionCounters.pruneFailures.Add(1)
			s3VersionCounters.pruned.Add(uint64(deleted))
			return deleted, fmt.Errorf("failed to delete expired file versions: %w", err)
		}
		failed := len(out.Errors)
		deleted += end - start - failed
		if failed > 0 {
			s3VersionCounters.pruneFailures.Add(uint64(failed))
		}
	}
	s3VersionCounters.pruned.Add(uint64(deleted))
	return deleted, nil
}

// PruneVersions applies count and age retention to every version folder of
// this storage, including folders whose file was renamed or deleted. It
// returns the number of deleted versions.
func (b *S3Backend) PruneVersions(ctx context.Context, now time.Time) (int, error) {
	if !b.versions.Enabled || (b.versions.MaxPerFile == 0 && b.versions.RetentionDays == 0) {
		return 0, nil
	}
	root := b.versionsRoot()
	groups := map[string][]string{} // version dir -> ids
	paginator := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(b.bucket),
		Prefix: aws.String(root),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return 0, fmt.Errorf("failed to list file versions for retention: %w", err)
		}
		for _, obj := range page.Contents {
			if obj.Key == nil {
				continue
			}
			dir, id := path.Split(*obj.Key)
			if validS3VersionID(id) {
				groups[dir] = append(groups[dir], id)
			}
		}
	}

	var toDelete []types.ObjectIdentifier
	for dir, ids := range groups {
		for _, id := range selectS3VersionsToPrune(ids, b.versions, now) {
			toDelete = append(toDelete, types.ObjectIdentifier{Key: aws.String(dir + id)})
		}
	}

	return b.deleteVersionObjects(ctx, toDelete)
}

// --- handler glue ----------------------------------------------------------

// s3VersionBackend returns the S3 backend behind a (possibly cached) storage
// backend when S3 versions are enabled for it, or nil.
func s3VersionBackend(backend StorageBackend) *S3Backend {
	switch b := backend.(type) {
	case *S3Backend:
		if b.versions.Enabled {
			return b
		}
	case *CachedBackend:
		return s3VersionBackend(b.backend)
	}
	return nil
}

// invalidateCachedPath drops cached Stat/List entries after a restore.
func invalidateCachedPath(backend StorageBackend, relPath string) {
	if cb, ok := backend.(*CachedBackend); ok {
		cb.invalidate(relPath)
	}
}

// runS3VersionRetention prunes versions in every active S3 external storage.
// Errors on one storage do not stop the others.
func (h *Handler) runS3VersionRetention(ctx context.Context, now time.Time) error {
	if h.storageRouter == nil || h.storageRouter.db == nil {
		return nil
	}
	rows, err := h.storageRouter.db.QueryContext(ctx, `
		SELECT id, backend_type, config_encrypted
		FROM external_storages
		WHERE backend_type = 's3' AND status = 'active'
	`)
	if err != nil {
		return fmt.Errorf("failed to list S3 storages for version retention: %w", err)
	}
	type storageRow struct{ id, backendType, config string }
	var storages []storageRow
	for rows.Next() {
		var r storageRow
		if err := rows.Scan(&r.id, &r.backendType, &r.config); err != nil {
			rows.Close()
			return fmt.Errorf("failed to read S3 storage row: %w", err)
		}
		storages = append(storages, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to list S3 storages for version retention: %w", err)
	}

	var firstErr error
	for _, st := range storages {
		backend, err := h.storageRouter.getOrCreateExternalBackend(st.id, st.backendType, st.config)
		if err != nil {
			s3VersionCounters.pruneFailures.Add(1)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		sb := s3VersionBackend(backend)
		if sb == nil {
			continue
		}
		if _, err := sb.PruneVersions(ctx, now); err != nil {
			s3VersionCounters.pruneFailures.Add(1)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

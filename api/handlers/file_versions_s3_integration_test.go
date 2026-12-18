package handlers

// Integration tests for S3 file versions against a real S3-compatible server
// (MinIO). They are skipped unless FH_TEST_S3_ENDPOINT, FH_TEST_S3_ACCESS_KEY
// and FH_TEST_S3_SECRET_KEY are set. Each test creates its own bucket.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func newS3IntegrationBackend(t *testing.T, cfg s3VersionConfig) *S3Backend {
	t.Helper()
	endpoint := os.Getenv("FH_TEST_S3_ENDPOINT")
	access := os.Getenv("FH_TEST_S3_ACCESS_KEY")
	secret := os.Getenv("FH_TEST_S3_SECRET_KEY")
	if endpoint == "" || access == "" || secret == "" {
		t.Skip("FH_TEST_S3_ENDPOINT/ACCESS_KEY/SECRET_KEY not set")
	}
	bucket := fmt.Sprintf("fh-verify-%d", time.Now().UnixNano())
	b, err := NewS3Backend(S3Config{
		Endpoint:        endpoint,
		Bucket:          bucket,
		AccessKeyID:     access,
		SecretAccessKey: secret,
		PathStyle:       true,
		Prefix:          "store",
	})
	if err != nil {
		t.Fatal(err)
	}
	b.versions = cfg
	ctx := context.Background()
	if _, err := b.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	t.Cleanup(func() {
		p := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		for p.HasMorePages() {
			page, err := p.NextPage(ctx)
			if err != nil {
				break
			}
			for _, o := range page.Contents {
				_, _ = b.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: o.Key})
			}
		}
		_, _ = b.client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})
	return b
}

func s3Put(t *testing.T, b StorageBackend, rel, content string) {
	t.Helper()
	if err := b.WriteFile(context.Background(), rel, strings.NewReader(content), int64(len(content))); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func s3Get(t *testing.T, b StorageBackend, rel string) string {
	t.Helper()
	rc, _, err := b.ReadFile(context.Background(), rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	return string(data)
}

func s3Versions(t *testing.T, b *S3Backend, rel string) []FileVersionResponse {
	t.Helper()
	v, err := b.ListVersions(context.Background(), rel)
	if err != nil {
		t.Fatalf("list versions %s: %v", rel, err)
	}
	return v
}

func s3VersionContent(t *testing.T, b *S3Backend, rel, id string) string {
	t.Helper()
	out, err := b.client.GetObject(context.Background(), &s3.GetObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(b.versionDirForKey(b.rawKey(rel)) + id),
	})
	if err != nil {
		t.Fatalf("get version %s/%s: %v", rel, id, err)
	}
	defer out.Body.Close()
	data, _ := io.ReadAll(out.Body)
	return string(data)
}

func s3CountVersionObjects(t *testing.T, b *S3Backend) int {
	t.Helper()
	n := 0
	p := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(b.bucket),
		Prefix: aws.String(b.versionsRoot()),
	})
	for p.HasMorePages() {
		page, err := p.NextPage(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		n += len(page.Contents)
	}
	return n
}

func TestS3VersionsOverwriteDeleteRestore(t *testing.T) {
	sb := newS3IntegrationBackend(t, s3VersionConfig{Enabled: true, MaxPerFile: 10})
	b := NewCachedBackend(sb, "it") // same wrapping as the storage router
	ctx := context.Background()

	s3Put(t, b, "docs/a.txt", "v1")
	if v := s3Versions(t, sb, "docs/a.txt"); len(v) != 0 {
		t.Fatalf("new file must have no versions, got %d", len(v))
	}

	s3Put(t, b, "docs/a.txt", "v2-")
	v := s3Versions(t, sb, "docs/a.txt")
	if len(v) != 1 || v[0].Size != 2 || s3VersionContent(t, sb, "docs/a.txt", v[0].ID) != "v1" {
		t.Fatalf("overwrite version = %+v", v)
	}
	if time.Since(v[0].CreatedAt) > time.Minute || !validS3VersionID(v[0].ID) {
		t.Fatalf("bad version metadata %+v", v[0])
	}

	if err := b.Delete(ctx, "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := sb.Exists(ctx, "docs/a.txt"); ok {
		t.Fatal("file still exists after delete")
	}
	v = s3Versions(t, sb, "docs/a.txt")
	if len(v) != 2 || s3VersionContent(t, sb, "docs/a.txt", v[0].ID) != "v2-" {
		t.Fatalf("delete version = %+v", v)
	}

	// Restore onto a deleted file: nothing current to preserve.
	if err := sb.RestoreVersion(ctx, "docs/a.txt", v[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := s3Get(t, sb, "docs/a.txt"); got != "v2-" {
		t.Fatalf("restored content = %q", got)
	}
	if n := len(s3Versions(t, sb, "docs/a.txt")); n != 2 {
		t.Fatalf("restore onto missing file created a version: %d", n)
	}

	// Restore the oldest: the current content is preserved first.
	oldest := v[len(v)-1].ID
	if err := sb.RestoreVersion(ctx, "docs/a.txt", oldest); err != nil {
		t.Fatal(err)
	}
	if got := s3Get(t, sb, "docs/a.txt"); got != "v1" {
		t.Fatalf("restored content = %q", got)
	}
	v = s3Versions(t, sb, "docs/a.txt")
	if len(v) != 3 || s3VersionContent(t, sb, "docs/a.txt", v[0].ID) != "v2-" {
		t.Fatalf("restore did not preserve current: %+v", v)
	}
	sorted := sort.SliceIsSorted(v, func(i, j int) bool { return v[i].ID > v[j].ID })
	if !sorted {
		t.Fatal("versions not newest first")
	}

	// Unknown and malformed IDs.
	if err := sb.RestoreVersion(ctx, "docs/a.txt", newS3VersionID(time.Now())); !errors.Is(err, ErrFileVersionNotFound) {
		t.Fatalf("unknown id err = %v", err)
	}
	if err := sb.RestoreVersion(ctx, "docs/a.txt", "../../x"); !errors.Is(err, ErrFileVersionNotFound) {
		t.Fatalf("malformed id err = %v", err)
	}
}

func TestS3VersionsHiddenPrefixDoesNotLeak(t *testing.T) {
	sb := newS3IntegrationBackend(t, s3VersionConfig{Enabled: true})
	b := NewCachedBackend(sb, "it")
	ctx := context.Background()

	s3Put(t, b, "a.txt", "aaaa")
	s3Put(t, b, "a.txt", "bb") // creates a 4-byte version
	s3Put(t, b, "dir/c.txt", "ccc")
	if n := s3CountVersionObjects(t, sb); n != 1 {
		t.Fatalf("version objects = %d", n)
	}

	entries, err := sb.ReadDir(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.EntryName)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "a.txt,dir" {
		t.Fatalf("root entries = %v", names)
	}

	var walked []string
	if err := sb.Walk(ctx, "", func(p string, info *StorageFileInfo, _ error) error {
		walked = append(walked, p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, p := range walked {
		if strings.Contains(p, s3VersionsDirName) {
			t.Fatalf("walk leaked %q (all: %v)", p, walked)
		}
	}

	size, err := sb.CalculateSize(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if size != 5 { // "bb" + "ccc"
		t.Fatalf("root size = %d, want 5", size)
	}

	if ok, _ := sb.Exists(ctx, s3VersionsDirName); ok {
		t.Fatal("Exists reported the version area")
	}
	if _, err := sb.Stat(ctx, s3VersionsDirName); !errors.Is(err, ErrStorageNotFound) {
		t.Fatalf("Stat on version area err = %v", err)
	}
	if _, _, err := sb.ReadFile(ctx, s3VersionsDirName+"/a.txt/x"); !errors.Is(err, ErrStorageNotFound) {
		t.Fatalf("ReadFile on version area err = %v", err)
	}
	if err := b.WriteFile(ctx, s3VersionsDirName+"/x", bytes.NewReader([]byte("x")), 1); !errors.Is(err, errS3ReservedPath) {
		t.Fatalf("WriteFile into version area err = %v", err)
	}
	if err := b.Mkdir(ctx, s3VersionsDirName); !errors.Is(err, errS3ReservedPath) {
		t.Fatalf("Mkdir version area err = %v", err)
	}
	if err := b.Rename(ctx, "a.txt", s3VersionsDirName+"/a.txt"); !errors.Is(err, errS3ReservedPath) {
		t.Fatalf("Rename into version area err = %v", err)
	}

	// Root DeleteAll removes user files but keeps the version area; and a
	// storage with only versions left is reported as empty.
	if err := b.DeleteAll(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if n := s3CountVersionObjects(t, sb); n != 1 {
		t.Fatalf("root DeleteAll removed versions: %d left", n)
	}
	if ok, _ := sb.Exists(ctx, ""); ok {
		t.Fatal("root with only versions should not report children")
	}
	entries, _ = sb.ReadDir(ctx, "")
	if len(entries) != 0 {
		t.Fatalf("root entries after DeleteAll = %v", entries)
	}
}

func TestS3VersionsRenameDoesNotDuplicate(t *testing.T) {
	sb := newS3IntegrationBackend(t, s3VersionConfig{Enabled: true})
	b := NewCachedBackend(sb, "it")
	ctx := context.Background()

	s3Put(t, b, "b.txt", "one")
	s3Put(t, b, "b.txt", "two")
	s3Put(t, b, "dir/x.txt", "x1")
	s3Put(t, b, "dir/x.txt", "x2")
	before := s3CountVersionObjects(t, sb)
	if before != 2 {
		t.Fatalf("version objects before rename = %d", before)
	}

	if err := b.Rename(ctx, "b.txt", "c.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.Rename(ctx, "dir", "dir2"); err != nil {
		t.Fatal(err)
	}
	if got := s3Get(t, sb, "c.txt"); got != "two" {
		t.Fatalf("renamed content = %q", got)
	}
	if n := s3CountVersionObjects(t, sb); n != before {
		t.Fatalf("rename changed version count %d -> %d", before, n)
	}
	if n := len(s3Versions(t, sb, "c.txt")); n != 0 {
		t.Fatalf("versions followed rename: %d", n)
	}
	if n := len(s3Versions(t, sb, "dir2/x.txt")); n != 0 {
		t.Fatalf("versions followed folder rename: %d", n)
	}
	if n := len(s3Versions(t, sb, "b.txt")); n != 1 {
		t.Fatalf("old history lost: %d", n)
	}
	// Root copy must not copy the version area either.
	if err := b.Copy(ctx, "", "copyroot"); err != nil {
		t.Fatal(err)
	}
	if n := s3CountVersionObjects(t, sb); n != before {
		t.Fatalf("root copy duplicated versions: %d", n)
	}
	if ok, _ := sb.Exists(ctx, "copyroot/"+s3VersionsDirName); ok {
		t.Fatal("root copy copied the version area")
	}
}

func TestS3VersionsRetention(t *testing.T) {
	sb := newS3IntegrationBackend(t, s3VersionConfig{Enabled: true, MaxPerFile: 3, RetentionDays: 30})
	ctx := context.Background()

	// Count limit is applied right after each preserve.
	for i := 0; i < 6; i++ {
		s3Put(t, sb, "d.txt", fmt.Sprintf("content-%d", i))
	}
	v := s3Versions(t, sb, "d.txt")
	if len(v) != 3 || s3VersionContent(t, sb, "d.txt", v[0].ID) != "content-4" {
		t.Fatalf("count retention = %+v", v)
	}

	// Age limit and orphaned history (file renamed away) in the periodic pass.
	oldID := newS3VersionID(time.Now().Add(-40 * 24 * time.Hour))
	for _, rel := range []string{"d.txt", "gone.txt"} {
		if _, err := sb.client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(sb.bucket),
			Key:    aws.String(sb.versionDirForKey(sb.rawKey(rel)) + oldID),
			Body:   strings.NewReader("old"),
		}); err != nil {
			t.Fatal(err)
		}
	}
	recentID := newS3VersionID(time.Now())
	if _, err := sb.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(sb.bucket),
		Key:    aws.String(sb.versionDirForKey(sb.rawKey("gone.txt")) + recentID),
		Body:   strings.NewReader("recent"),
	}); err != nil {
		t.Fatal(err)
	}

	deleted, err := sb.PruneVersions(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("pruned %d, want 2", deleted)
	}
	if n := len(s3Versions(t, sb, "d.txt")); n != 3 {
		t.Fatalf("d.txt versions after prune = %d", n)
	}
	g := s3Versions(t, sb, "gone.txt")
	if len(g) != 1 || g[0].ID != recentID {
		t.Fatalf("gone.txt versions after prune = %+v", g)
	}
}

func TestS3VersionsDisabled(t *testing.T) {
	sb := newS3IntegrationBackend(t, s3VersionConfig{Enabled: false, MaxPerFile: 3})
	ctx := context.Background()
	s3Put(t, sb, "e.txt", "1")
	s3Put(t, sb, "e.txt", "2")
	if err := sb.Delete(ctx, "e.txt"); err != nil {
		t.Fatal(err)
	}
	if n := s3CountVersionObjects(t, sb); n != 0 {
		t.Fatalf("disabled versions still stored %d objects", n)
	}
	// The reserved prefix stays protected even when versions are off.
	if err := sb.Mkdir(ctx, s3VersionsDirName); !errors.Is(err, errS3ReservedPath) {
		t.Fatalf("Mkdir err = %v", err)
	}
}

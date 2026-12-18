package handlers

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

func TestIsS3ReservedRelPath(t *testing.T) {
	cases := map[string]bool{
		"":                          false,
		"a.txt":                     false,
		"dir/.filehatch-versions":   false, // only the storage root is reserved
		".filehatch-versions":       true,
		"/.filehatch-versions":      true,
		".filehatch-versions/x/y":   true,
		"./.filehatch-versions/x":   true,
		"a/../.filehatch-versions":  true,
		".filehatch-versionsX/file": false,
		".FILEHATCH-VERSIONS/file":  false, // S3 keys are case sensitive
	}
	for in, want := range cases {
		if got := isS3ReservedRelPath(in); got != want {
			t.Errorf("isS3ReservedRelPath(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestS3KeyRejectsReservedPrefix(t *testing.T) {
	for _, prefix := range []string{"", "store"} {
		b := &S3Backend{prefix: prefix}
		if _, err := b.key(".filehatch-versions/a.txt/x"); !errors.Is(err, errS3ReservedPath) {
			t.Fatalf("prefix %q: expected reserved path error, got %v", prefix, err)
		}
		k, err := b.key("docs/a.txt")
		if err != nil {
			t.Fatalf("prefix %q: unexpected error %v", prefix, err)
		}
		want := "docs/a.txt"
		if prefix != "" {
			want = prefix + "/docs/a.txt"
		}
		if k != want {
			t.Fatalf("key = %q, want %q", k, want)
		}
	}
}

func TestS3VersionKeys(t *testing.T) {
	b := &S3Backend{prefix: "store"}
	if got := b.versionsRoot(); got != "store/.filehatch-versions/" {
		t.Fatalf("versionsRoot = %q", got)
	}
	if got := b.versionDirForKey("store/docs/a.txt"); got != "store/.filehatch-versions/docs/a.txt/" {
		t.Fatalf("versionDirForKey = %q", got)
	}
	if !b.isVersionKey("store/.filehatch-versions/docs/a.txt/x") || b.isVersionKey("store/docs/a.txt") {
		t.Fatal("isVersionKey mismatch")
	}
	nb := &S3Backend{}
	if got := nb.versionsRoot(); got != ".filehatch-versions/" {
		t.Fatalf("versionsRoot without prefix = %q", got)
	}
	if got := nb.versionDirForKey("a.txt"); got != ".filehatch-versions/a.txt/" {
		t.Fatalf("versionDirForKey without prefix = %q", got)
	}
}

func TestS3VersionIDFormat(t *testing.T) {
	now := time.Date(2026, 12, 17, 11, 22, 33, 123456789, time.FixedZone("KST", 9*3600))
	id := newS3VersionID(now)
	if !validS3VersionID(id) {
		t.Fatalf("generated id %q is not valid", id)
	}
	if !strings.HasPrefix(id, "20261217T022233.123456789Z-") {
		t.Fatalf("id %q does not use UTC time", id)
	}
	if got := s3VersionTime(id); !got.Equal(now) {
		t.Fatalf("s3VersionTime = %v, want %v", got, now)
	}
	if a, b := newS3VersionID(now), newS3VersionID(now); a == b {
		t.Fatal("ids generated at the same instant must differ")
	}
	bad := []string{
		"",
		"../../etc",
		"20261217T022233.123456789Z-0123456789abcdeF",
		"20261217T022233.123456789Z-0123456789abcde",
		"20261217T022233.123456789Z_0123456789abcdef",
		"20261317T022233.123456789Z-0123456789abcdef",
		"20261217T022233.123456789Z-0123456789abcdef/x",
		"20261217T022233.12345678Z-0123456789abcdef0",
	}
	for _, id := range bad {
		if validS3VersionID(id) {
			t.Errorf("validS3VersionID(%q) = true", id)
		}
	}
}

func s3TestID(t time.Time, n int) string {
	return t.UTC().Format(s3VersionTimeLayout) + fmt.Sprintf("-%016x", n)
}

func TestSelectS3VersionsToPrune(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	var ids []string
	for i := 0; i < 5; i++ {
		ids = append(ids, s3TestID(now.Add(-time.Duration(i)*time.Hour), i))
	}
	old := s3TestID(now.Add(-40*24*time.Hour), 9)
	ids = append(ids, old, "garbage")

	got := selectS3VersionsToPrune(ids, s3VersionConfig{Enabled: true, MaxPerFile: 3}, now)
	want := map[string]bool{ids[3]: true, ids[4]: true, old: true}
	if len(got) != len(want) {
		t.Fatalf("count prune = %v", got)
	}
	for _, id := range got {
		if !want[id] {
			t.Fatalf("unexpected prune %q", id)
		}
	}

	got = selectS3VersionsToPrune(ids, s3VersionConfig{Enabled: true, RetentionDays: 30}, now)
	if len(got) != 1 || got[0] != old {
		t.Fatalf("age prune = %v", got)
	}

	if got := selectS3VersionsToPrune(ids, s3VersionConfig{Enabled: true}, now); len(got) != 0 {
		t.Fatalf("unlimited prune = %v", got)
	}
}

func TestLoadS3VersionConfigFromEnv(t *testing.T) {
	t.Setenv("FILE_VERSIONS_ENABLED", "")
	t.Setenv("FILE_VERSIONS_S3_ENABLED", "")
	t.Setenv("FILE_VERSIONS_MAX_PER_FILE", "7")
	t.Setenv("FILE_VERSIONS_RETENTION_DAYS", "9")
	cfg := loadS3VersionConfigFromEnv()
	if !cfg.Enabled || cfg.MaxPerFile != 7 || cfg.RetentionDays != 9 {
		t.Fatalf("default cfg = %+v", cfg)
	}
	t.Setenv("FILE_VERSIONS_S3_ENABLED", "false")
	if loadS3VersionConfigFromEnv().Enabled {
		t.Fatal("FILE_VERSIONS_S3_ENABLED=false must disable")
	}
	t.Setenv("FILE_VERSIONS_S3_ENABLED", "true")
	t.Setenv("FILE_VERSIONS_ENABLED", "false")
	if loadS3VersionConfigFromEnv().Enabled {
		t.Fatal("FILE_VERSIONS_ENABLED=false must disable S3 versions too")
	}
}

func TestS3VersionBackendUnwrapsCache(t *testing.T) {
	on := &S3Backend{versions: s3VersionConfig{Enabled: true}}
	off := &S3Backend{}
	if s3VersionBackend(NewCachedBackend(on, "m")) != on {
		t.Fatal("expected cached S3 backend to unwrap")
	}
	if s3VersionBackend(on) != on {
		t.Fatal("expected direct S3 backend")
	}
	if s3VersionBackend(off) != nil || s3VersionBackend(NewCachedBackend(off, "m")) != nil {
		t.Fatal("disabled backend must return nil")
	}
	if s3VersionBackend(NewLocalBackend(t.TempDir(), false)) != nil {
		t.Fatal("local backend must return nil")
	}
}

func TestIsS3NotFound(t *testing.T) {
	if !isS3NotFound(&types.NotFound{}) || !isS3NotFound(fmt.Errorf("wrap: %w", &types.NoSuchKey{})) {
		t.Fatal("expected not found")
	}
	if isS3NotFound(errors.New("access denied")) || isS3NotFound(nil) {
		t.Fatal("unexpected not found")
	}
}

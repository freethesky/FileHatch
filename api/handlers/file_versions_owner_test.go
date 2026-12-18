//go:build unix

package handlers

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A restore must keep the replaced file's owner so an SMB user (who owns
// files written over SMB) can still edit the file after a web restore.
func TestFileVersions_RestoreKeepsFileOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root (CAP_CHOWN) to create a file owned by another uid")
	}
	dataRoot := t.TempDir()
	store := useFileVersionStore(t, dataRoot, unlimitedVersionConfig())
	path := filepath.Join(dataRoot, "users", "alice", "doc.txt")
	writeTestFile(t, path, "v1")
	if err := os.Chown(path, 1000, 100); err != nil {
		t.Fatal(err)
	}
	// Overwrite in place (as Samba does) so the owner stays 1000.
	if err := versionedWrite(dataRoot, path, "smb", func() error {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteString("v2")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	versions, err := store.List(path)
	if err != nil || len(versions) == 0 {
		t.Fatalf("expected a stored version, got %v (err %v)", versions, err)
	}
	if err := store.Restore(path, versions[len(versions)-1].ID, "tester"); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, path); got != "v1" {
		t.Fatalf("content after restore = %q, want v1", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	if st.Uid != 1000 || st.Gid != 100 {
		t.Fatalf("owner after restore = %d:%d, want 1000:100", st.Uid, st.Gid)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("mode after restore = %v, want 0644", info.Mode().Perm())
	}
}

//go:build unix

package handlers

import (
	"os"
	"syscall"
)

// copyFileOwner gives path the owner and group of the file described by info.
// A restore replaces the target with a new file created by the API process
// (root); without this, a file written over SMB would become root-owned and
// its SMB owner could no longer edit it. Needs CAP_CHOWN; failures are
// ignored so a restore never fails only because ownership could not be kept.
func copyFileOwner(path string, info os.FileInfo) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	_ = os.Lchown(path, int(st.Uid), int(st.Gid))
}

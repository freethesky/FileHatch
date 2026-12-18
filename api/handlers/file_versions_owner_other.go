//go:build !unix

package handlers

import "os"

// copyFileOwner is a no-op where Unix ownership does not apply.
func copyFileOwner(path string, info os.FileInfo) {}

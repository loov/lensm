// Package fileinfo compares snapshots of input files.
package fileinfo

import "os"

// Same checks for both replacement and in-place changes.
func Same(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

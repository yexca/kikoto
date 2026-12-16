//go:build !linux && !darwin && !windows

package httpapi

import "os"

// fileRevisionStamp adds nothing where the platform's file identity is not
// read; a file's revision is then its size and modification time.
func fileRevisionStamp(*os.File, os.FileInfo) string {
	return ""
}

//go:build darwin

package httpapi

import (
	"fmt"
	"os"
	"syscall"
)

// fileRevisionStamp is the device, inode, and status change time of the
// file; see the Linux version.
func fileRevisionStamp(_ *os.File, info os.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d.%d", stat.Dev, stat.Ino, stat.Ctimespec.Sec, stat.Ctimespec.Nsec)
}

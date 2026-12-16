//go:build linux

package httpapi

import (
	"fmt"
	"os"
	"syscall"
)

// fileRevisionStamp is what tells a file rewritten in place from the one it
// replaced when its size and modification time were kept: its device and
// inode, which change when another file is renamed over it, and its status
// change time, which every write and every change of the modification time
// moves and no tool sets back.
func fileRevisionStamp(_ *os.File, info os.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d.%d", stat.Dev, stat.Ino, stat.Ctim.Sec, stat.Ctim.Nsec)
}

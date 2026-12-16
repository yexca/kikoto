//go:build windows

package httpapi

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileBasicInfo is FILE_BASIC_INFO, which x/sys/windows does not declare.
type fileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

// fileRevisionStamp is the volume, file index, and change time of the open
// file: the counterparts of the device, inode, and status change time the
// Linux version reads.
func fileRevisionStamp(file *os.File, _ os.FileInfo) string {
	handle := windows.Handle(file.Fd())
	var identity windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &identity); err != nil {
		return ""
	}
	var basic fileBasicInfo
	if err := windows.GetFileInformationByHandleEx(handle, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))); err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d", identity.VolumeSerialNumber, identity.FileIndexHigh, identity.FileIndexLow, basic.ChangeTime)
}

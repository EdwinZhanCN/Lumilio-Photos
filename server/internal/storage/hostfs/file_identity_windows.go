//go:build windows

package hostfs

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// FileIdentity returns the native identity kind, value, and change time of an
// opened file, or nils when the platform cannot prove one.
func FileIdentity(opened *os.File, _ os.FileInfo) (*string, *string, *int64) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(opened.Fd()), &info); err != nil {
		return nil, nil, nil
	}
	kind := "windows-volume-file-index-v1"
	value := fmt.Sprintf("%d:%d:%d", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow)
	return &kind, &value, nil
}

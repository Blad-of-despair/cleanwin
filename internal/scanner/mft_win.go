//go:build windows

package scanner

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// ErrMFTUnavailable is returned when raw NTFS $MFT access cannot be used (e.g. non-elevated or non-NTFS).
var ErrMFTUnavailable = errors.New("raw NTFS MFT backend requires elevation and an NTFS volume (phase 2)")

// MFTScanner is the phase-2 elevated raw NTFS $MFT backend placeholder behind the Scanner interface.
// In auto mode, IsMFTAvailable returns false until the $MFT record/runlist parser lands.
type MFTScanner struct{}

func (s *MFTScanner) Name() string {
	return "ntfs-mft"
}

// IsMFTAvailable checks whether the current process is elevated and root resides on an NTFS volume.
// Currently returns false so auto mode cleanly uses the parallel Win32 scanner until phase 2.
func IsMFTAvailable(root string) bool {
	_ = isElevated()
	_ = isNTFSVolume(root)
	return false
}

func (s *MFTScanner) Scan(_ context.Context, root string, _ ScanOptions, _ func(ScanStats)) (*Tree, error) {
	if !isElevated() {
		return nil, fmt.Errorf("%w: process is not running as Administrator", ErrMFTUnavailable)
	}
	if !isNTFSVolume(root) {
		return nil, fmt.Errorf("%w: volume for %s is not NTFS", ErrMFTUnavailable, root)
	}
	return nil, fmt.Errorf("%w: parser not yet enabled; use --backend=walk or --backend=auto", ErrMFTUnavailable)
}

func isElevated() bool {
	token := windows.GetCurrentProcessToken()
	return token.IsElevated()
}

func isNTFSVolume(path string) bool {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return false
	}
	root := vol + `\`
	rootPtr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	var fsName [64]uint16
	err = windows.GetVolumeInformation(rootPtr, nil, 0, nil, nil, nil, &fsName[0], uint32(len(fsName)))
	if err != nil {
		return false
	}
	return strings.EqualFold(windows.UTF16ToString(fsName[:]), "NTFS")
}

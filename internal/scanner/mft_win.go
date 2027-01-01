//go:build windows

package scanner

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fsctlGetNTFSVolumeData = 0x00090064

	ntfsAttrStdInfo  = 0x10
	ntfsAttrFileName = 0x30
	ntfsAttrData     = 0x80
	ntfsAttrEnd      = 0xFFFFFFFF

	ntfsRecInUse  = 0x0001
	ntfsRecIsDir  = 0x0002
	ntfsRootRecID = 5
)

// ErrMFTUnavailable is returned when raw NTFS $MFT access cannot be used (e.g. non-elevated or non-NTFS).
var ErrMFTUnavailable = errors.New("raw NTFS MFT backend requires elevation and an NTFS volume")

// MFTScanner reads the NTFS Master File Table directly when running elevated.
type MFTScanner struct{}

func (s *MFTScanner) Name() string {
	return "ntfs-mft"
}

// IsMFTAvailable checks whether the process is elevated and root is on an NTFS volume.
func IsMFTAvailable(root string) bool {
	if !isElevated() || !isNTFSVolume(root) {
		return false
	}
	// Only use raw $MFT when scanning a volume root like C:\.
	vol := filepath.VolumeName(root)
	clean := strings.TrimRight(filepath.Clean(root), `\`)
	return vol != "" && strings.EqualFold(clean, vol)
}

type ntfsVolumeData struct {
	VolumeSerialNumber           int64
	NumberSectors                  int64
	TotalClusters                  int64
	FreeClusters                   int64
	TotalReserved                  int64
	BytesPerSector                 uint32
	BytesPerCluster                uint32
	BytesPerFileRecordSegment      uint32
	ClustersPerFileRecordSegment   uint32
	MftValidDataLength             int64
	MftStartLcn                    int64
	Mft2StartLcn                   int64
	MftZoneStart                   int64
	MftZoneEnd                     int64
}

type mftRun struct {
	lcn   int64 // -1 = sparse run
	count int64 // in clusters
}

type mftEntry struct {
	parent  uint64
	name    string
	size    uint64
	modTime int64
	flags   uint8
	valid   bool
}

func (s *MFTScanner) Scan(ctx context.Context, root string, _ ScanOptions, onProgress func(ScanStats)) (*Tree, error) {
	if !isElevated() {
		return nil, fmt.Errorf("%w: process is not running as Administrator", ErrMFTUnavailable)
	}
	if !isNTFSVolume(root) {
		return nil, fmt.Errorf("%w: volume for %s is not NTFS", ErrMFTUnavailable, root)
	}
	start := time.Now()
	vol := filepath.VolumeName(root)
	if vol == "" {
		return nil, fmt.Errorf("%w: invalid volume path %s", ErrMFTUnavailable, root)
	}
	devPath := `\\.\` + vol
	devPtr, err := windows.UTF16PtrFromString(devPath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		devPtr,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_SEQUENTIAL_SCAN,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("%w: open %s: %v", ErrMFTUnavailable, devPath, err)
	}
	defer windows.CloseHandle(h)

	var vd ntfsVolumeData
	var ret uint32
	if err := windows.DeviceIoControl(
		h,
		fsctlGetNTFSVolumeData,
		nil, 0,
		(*byte)(unsafe.Pointer(&vd)),
		uint32(unsafe.Sizeof(vd)),
		&ret,
		nil,
	); err != nil {
		return nil, fmt.Errorf("FSCTL_GET_NTFS_VOLUME_DATA failed: %w", err)
	}

	bytesPerRec := int(vd.BytesPerFileRecordSegment)
	bytesPerCluster := int64(vd.BytesPerCluster)
	bytesPerSector := int(vd.BytesPerSector)
	if bytesPerRec <= 0 || bytesPerCluster <= 0 || bytesPerSector <= 0 {
		return nil, errors.New("invalid NTFS geometry reported by volume")
	}

	// Read MFT record #0 ($MFT itself) to get its exact (possibly fragmented) cluster runlist.
	rec0 := make([]byte, bytesPerRec)
	if err := readVolumeAt(h, vd.MftStartLcn*bytesPerCluster, rec0); err != nil {
		return nil, fmt.Errorf("read $MFT record 0: %w", err)
	}
	if !applyFixups(rec0, bytesPerSector) {
		return nil, errors.New("$MFT record 0 fixup validation failed")
	}
	runs := parseMFTDataRuns(rec0)
	if len(runs) == 0 {
		// Fallback to single contiguous run using MftValidDataLength.
		clusters := (vd.MftValidDataLength + bytesPerCluster - 1) / bytesPerCluster
		runs = []mftRun{{lcn: vd.MftStartLcn, count: clusters}}
	}

	estRecords := int(vd.MftValidDataLength / int64(bytesPerRec))
	if estRecords < 1024 {
		estRecords = 1024
	}
	entries := make(map[uint64]mftEntry, estRecords/2)
	children := make(map[uint64][]uint64, estRecords/8)

	const chunkBytes = 4 * 1024 * 1024
	buf := make([]byte, chunkBytes)
	var recID uint64
	var files, dirs, totalBytes, reparse, cloud uint64
	lastProg := start

	for _, run := range runs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if run.lcn < 0 {
			// Sparse run: advance record ID counter only.
			recID += uint64((run.count * bytesPerCluster) / int64(bytesPerRec))
			continue
		}
		runOffset := run.lcn * bytesPerCluster
		runRemaining := run.count * bytesPerCluster

		for runRemaining > 0 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			toRead := int64(len(buf))
			if toRead > runRemaining {
				toRead = runRemaining
			}
			// Keep read aligned to record size.
			toRead -= toRead % int64(bytesPerRec)
			if toRead == 0 {
				break
			}
			if err := readVolumeAt(h, runOffset, buf[:toRead]); err != nil {
				break
			}
			for off := int64(0); off < toRead; off += int64(bytesPerRec) {
				rec := buf[off : off+int64(bytesPerRec)]
				e, ok := parseMFTRecord(rec, bytesPerSector)
				if ok && e.valid {
					entries[recID] = e
					if recID != ntfsRootRecID {
						children[e.parent] = append(children[e.parent], recID)
					}
					if e.flags&FlagDir != 0 {
						dirs++
					} else {
						files++
						totalBytes += e.size
						if e.flags&FlagCloudPlaceholder != 0 {
							cloud++
						}
					}
					if e.flags&FlagReparse != 0 {
						reparse++
					}
				}
				recID++
			}
			runOffset += toRead
			runRemaining -= toRead

			if onProgress != nil && time.Since(lastProg) >= 150*time.Millisecond {
				lastProg = time.Now()
				onProgress(ScanStats{
					Files:      files,
					Dirs:       dirs,
					TotalBytes: totalBytes,
					Reparse:    reparse,
					CloudFiles: cloud,
					Elapsed:    time.Since(start),
				})
			}
		}
	}

	// Build BFS parent-indexed flat Tree starting from NTFS root record #5.
	absRoot := filepath.Clean(vol + `\`)
	nodes := make([]Node, 0, len(entries)+1)
	nodes = append(nodes, Node{
		Parent: NoParent,
		Name:   absRoot,
		Flags:  FlagDir,
	})
	type qItem struct {
		recID  uint64
		nodeID uint32
	}
	queue := []qItem{{recID: ntfsRootRecID, nodeID: 0}}
	visited := make(map[uint64]bool, len(children))
	visited[ntfsRootRecID] = true

	var finalFiles, finalDirs, finalBytes uint64
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		kids := children[cur.recID]
		for _, kidID := range kids {
			if visited[kidID] {
				continue
			}
			e, ok := entries[kidID]
			if !ok {
				continue
			}
			// Skip NTFS internal metadata files in root ($MFT, $LogFile, $Volume, etc.).
			if cur.recID == ntfsRootRecID && strings.HasPrefix(e.name, "$") && !strings.EqualFold(e.name, "$Recycle.Bin") {
				continue
			}
			nid := uint32(len(nodes))
			nodes = append(nodes, Node{
				Parent:  cur.nodeID,
				Name:    e.name,
				Size:    e.size,
				ModTime: e.modTime,
				Flags:   e.flags,
			})
			if e.flags&FlagDir != 0 {
				finalDirs++
				if e.flags&FlagReparse == 0 {
					visited[kidID] = true
					queue = append(queue, qItem{recID: kidID, nodeID: nid})
				}
			} else {
				finalFiles++
				finalBytes += e.size
			}
		}
	}

	tree := &Tree{
		Root:     absRoot,
		Backend:  s.Name(),
		Nodes:    nodes,
		Duration: time.Since(start),
		Stats: ScanStats{
			Files:      finalFiles,
			Dirs:       finalDirs,
			TotalBytes: finalBytes,
			Reparse:    reparse,
			CloudFiles: cloud,
			Elapsed:    time.Since(start),
		},
	}
	tree.Rollup()
	if onProgress != nil {
		onProgress(tree.Stats)
	}
	return tree, nil
}

func readVolumeAt(h windows.Handle, offset int64, buf []byte) error {
	var ov windows.Overlapped
	ov.Offset = uint32(offset)
	ov.OffsetHigh = uint32(offset >> 32)
	var done uint32
	if err := windows.ReadFile(h, buf, &done, &ov); err != nil {
		return err
	}
	if int(done) != len(buf) {
		return fmt.Errorf("short volume read: got %d of %d bytes", done, len(buf))
	}
	return nil
}

// applyFixups applies NTFS Update Sequence Array (USA) fixups to an MFT record in place.
func applyFixups(rec []byte, bytesPerSector int) bool {
	if len(rec) < 48 || string(rec[0:4]) != "FILE" {
		return false
	}
	usaOff := int(binary.LittleEndian.Uint16(rec[4:6]))
	usaCount := int(binary.LittleEndian.Uint16(rec[6:8]))
	if usaOff <= 0 || usaCount < 2 || usaOff+usaCount*2 > len(rec) {
		return false
	}
	updateSeq := binary.LittleEndian.Uint16(rec[usaOff : usaOff+2])
	for i := 1; i < usaCount; i++ {
		end := i * bytesPerSector
		if end > len(rec) || end < 2 {
			return false
		}
		if binary.LittleEndian.Uint16(rec[end-2:end]) != updateSeq {
			return false
		}
		fixVal := binary.LittleEndian.Uint16(rec[usaOff+i*2 : usaOff+i*2+2])
		binary.LittleEndian.PutUint16(rec[end-2:end], fixVal)
	}
	return true
}

// parseMFTRecord extracts parent ID, preferred filename, size, modtime, and flags from one MFT record.
func parseMFTRecord(rec []byte, bytesPerSector int) (mftEntry, bool) {
	if !applyFixups(rec, bytesPerSector) {
		return mftEntry{}, false
	}
	recFlags := binary.LittleEndian.Uint16(rec[22:24])
	if recFlags&ntfsRecInUse == 0 {
		return mftEntry{}, false
	}
	var e mftEntry
	if recFlags&ntfsRecIsDir != 0 {
		e.flags |= FlagDir
	}

	attrOff := int(binary.LittleEndian.Uint16(rec[20:22]))
	bestNS := byte(2) // Prefer Win32(1) or Win32+DOS(3) over DOS-only(2)
	hasName := false
	var winAttrs uint32

	for attrOff+16 <= len(rec) {
		attrType := binary.LittleEndian.Uint32(rec[attrOff : attrOff+4])
		if attrType == ntfsAttrEnd || attrType == 0 {
			break
		}
		attrLen := int(binary.LittleEndian.Uint32(rec[attrOff+4 : attrOff+8]))
		if attrLen < 16 || attrOff+attrLen > len(rec) {
			break
		}
		nonRes := rec[attrOff+8]
		nameLen := int(rec[attrOff+9])

		switch attrType {
		case ntfsAttrStdInfo:
			if nonRes == 0 {
				valOff := int(binary.LittleEndian.Uint16(rec[attrOff+20 : attrOff+22]))
				p := attrOff + valOff
				if p+36 <= attrOff+attrLen {
					// LastModifiedTime at +8 (Win32 FILETIME), FileAttributes at +32.
					ft := int64(binary.LittleEndian.Uint64(rec[p+8 : p+16]))
					if ft > 0 {
						e.modTime = filetimeToUnixNano(ft)
					}
					winAttrs = binary.LittleEndian.Uint32(rec[p+32 : p+36])
				}
			}
		case ntfsAttrFileName:
			if nonRes == 0 {
				valOff := int(binary.LittleEndian.Uint16(rec[attrOff+20 : attrOff+22]))
				p := attrOff + valOff
				if p+66 <= attrOff+attrLen {
					parentRef := binary.LittleEndian.Uint64(rec[p:p+8]) & 0x0000FFFFFFFFFFFF
					fnLen := int(rec[p+64])
					ns := rec[p+65]
					if p+66+fnLen*2 <= attrOff+attrLen {
						// Prefer Win32/POSIX (0,1,3) over DOS-only (2).
						if !hasName || (bestNS == 2 && ns != 2) || (ns == 1 && bestNS != 1) {
							u16 := make([]uint16, fnLen)
							for k := 0; k < fnLen; k++ {
								u16[k] = binary.LittleEndian.Uint16(rec[p+66+k*2 : p+66+k*2+2])
							}
							e.parent = parentRef
							e.name = string(utf16.Decode(u16))
							bestNS = ns
							hasName = true
						}
					}
				}
			}
		case ntfsAttrData:
			// Unnamed primary $DATA stream only.
			if nameLen == 0 && e.flags&FlagDir == 0 {
				if nonRes == 0 {
					e.size = uint64(binary.LittleEndian.Uint32(rec[attrOff+16 : attrOff+20]))
				} else if attrOff+56 <= attrOff+attrLen {
					e.size = binary.LittleEndian.Uint64(rec[attrOff+48 : attrOff+56])
				}
			}
		}
		attrOff += attrLen
	}

	if !hasName || e.name == "" {
		return mftEntry{}, false
	}
	if winAttrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		e.flags |= FlagReparse
	}
	if winAttrs&(windows.FILE_ATTRIBUTE_OFFLINE|fileAttributeRecallOnDataAccess|fileAttributeRecallOnOpen) != 0 {
		e.flags |= FlagCloudPlaceholder
		e.size = 0
	}
	e.valid = true
	return e, true
}

func parseMFTDataRuns(rec0 []byte) []mftRun {
	attrOff := int(binary.LittleEndian.Uint16(rec0[20:22]))
	for attrOff+16 <= len(rec0) {
		attrType := binary.LittleEndian.Uint32(rec0[attrOff : attrOff+4])
		if attrType == ntfsAttrEnd || attrType == 0 {
			break
		}
		attrLen := int(binary.LittleEndian.Uint32(rec0[attrOff+4 : attrOff+8]))
		if attrLen < 16 || attrOff+attrLen > len(rec0) {
			break
		}
		if attrType == ntfsAttrData && rec0[attrOff+8] == 1 && rec0[attrOff+9] == 0 {
			runOff := int(binary.LittleEndian.Uint16(rec0[attrOff+32 : attrOff+34]))
			return decodeDataRuns(rec0[attrOff+runOff : attrOff+attrLen])
		}
		attrOff += attrLen
	}
	return nil
}

func decodeDataRuns(data []byte) []mftRun {
	var runs []mftRun
	pos := 0
	var curLCN int64
	for pos < len(data) {
		hdr := data[pos]
		if hdr == 0 {
			break
		}
		pos++
		lenBytes := int(hdr & 0x0F)
		offBytes := int((hdr >> 4) & 0x0F)
		if lenBytes == 0 || pos+lenBytes+offBytes > len(data) {
			break
		}
		var count int64
		for i := 0; i < lenBytes; i++ {
			count |= int64(data[pos+i]) << (8 * i)
		}
		pos += lenBytes

		if offBytes == 0 {
			runs = append(runs, mftRun{lcn: -1, count: count})
			continue
		}
		var delta int64
		for i := 0; i < offBytes; i++ {
			delta |= int64(data[pos+i]) << (8 * i)
		}
		// Sign-extend two's complement offset.
		if data[pos+offBytes-1]&0x80 != 0 {
			delta |= ^int64(0) << (8 * offBytes)
		}
		pos += offBytes
		curLCN += delta
		runs = append(runs, mftRun{lcn: curLCN, count: count})
	}
	return runs
}

func filetimeToUnixNano(ft int64) int64 {
	const epochDiff = int64(116444736000000000) // 100ns intervals between 1601 and 1970
	return (ft - epochDiff) * 100
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func isNTFSVolume(path string) bool {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return false
	}
	rootPtr, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return false
	}
	var fsName [64]uint16
	if err := windows.GetVolumeInformation(rootPtr, nil, 0, nil, nil, nil, &fsName[0], uint32(len(fsName))); err != nil {
		return false
	}
	return strings.EqualFold(syscall.UTF16ToString(fsName[:]), "NTFS")
}

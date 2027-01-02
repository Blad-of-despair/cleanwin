//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"cleanwin/internal/cleaner"
)

var (
	ole32DLL                        = windows.NewLazySystemDLL("ole32.dll")
	gdi32DLL                        = windows.NewLazySystemDLL("gdi32.dll")
	procCoInitializeEx              = ole32DLL.NewProc("CoInitializeEx")
	procSHCreateItemFromParsingName = shell32App.NewProc("SHCreateItemFromParsingName")
	procGetObjectW                  = gdi32DLL.NewProc("GetObjectW")
	procCreateCompatibleDC          = gdi32DLL.NewProc("CreateCompatibleDC")
	procDeleteDC                    = gdi32DLL.NewProc("DeleteDC")
	procGetDIBits                   = gdi32DLL.NewProc("GetDIBits")
	procDeleteObject                = gdi32DLL.NewProc("DeleteObject")

	// IID_IShellItemImageFactory = {bcc18b79-ba16-442f-80c4-8a59c30c463b}
	iidIShellItemImageFactory = windows.GUID{
		Data1: 0xbcc18b79,
		Data2: 0xba16,
		Data3: 0x442f,
		Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b},
	}
)

const (
	coinitApartmentThreaded = 0x2
	siigbfBiggerSizeOK      = 0x01
	siigbfThumbnailOnly     = 0x08
	biRGB                   = 0
	dibRGBColors            = 0
	maxThumbCacheEntries    = 400
)

type winBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type iShellItemImageFactoryVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	GetImage       uintptr
}

type iShellItemImageFactory struct {
	vtbl *iShellItemImageFactoryVtbl
}

type thumbReq struct {
	path string
	ext  string
	size int
	gen  uint64
	resp chan thumbResp
}

type thumbResp struct {
	dataURI string
	err     error
}

var (
	thumbOnce     sync.Once
	thumbQueue    chan thumbReq
	thumbGen      atomic.Uint64
	thumbCacheMu  sync.Mutex
	thumbCache    = make(map[string]string)
	thumbCacheOrd []string
)

var thumbImageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true,
	".bmp": true, ".ico": true, ".tif": true, ".tiff": true, ".heic": true, ".avif": true,
}

var thumbHeavyExts = map[string]bool{
	// Videos & PDFs use heavier shell preview/codec handlers that can stall or lock removable drives.
	".mp4": true, ".mkv": true, ".mov": true, ".avi": true, ".webm": true,
	".wmv": true, ".m4v": true, ".mpeg": true, ".mpg": true, ".pdf": true,
}

// CancelPendingThumbnails bumps the generation counter so stale thumbnail jobs from a
// previously opened folder are skipped immediately without hitting disk.
func (a *App) CancelPendingThumbnails() {
	thumbGen.Add(1)
}

func invalidateThumbPrefix(path string) {
	prefix := strings.ToLower(filepath.Clean(path))
	thumbCacheMu.Lock()
	defer thumbCacheMu.Unlock()
	kept := thumbCacheOrd[:0]
	for _, k := range thumbCacheOrd {
		if strings.HasPrefix(k, prefix+"|") || strings.HasPrefix(k, prefix+`\`) {
			delete(thumbCache, k)
			continue
		}
		kept = append(kept, k)
	}
	thumbCacheOrd = kept
}

func (a *App) startThumbWorkers() {
	thumbOnce.Do(func() {
		thumbQueue = make(chan thumbReq, 48)
		// Single dedicated STA worker keeps CPU/RAM overhead low and avoids concurrent codec locks.
		go func() {
			runtime.LockOSThread()
			_, _, _ = procCoInitializeEx.Call(0, coinitApartmentThreaded)
			for req := range thumbQueue {
				if req.gen != thumbGen.Load() || a.isVolumeBusy(req.path) {
					req.resp <- thumbResp{}
					continue
				}
				fi, err := os.Stat(req.path)
				if err != nil || fi.IsDir() {
					req.resp <- thumbResp{}
					continue
				}
				cacheKey := fmt.Sprintf("%s|%d|%d|%d", strings.ToLower(req.path), fi.ModTime().UnixNano(), fi.Size(), req.size)
				thumbCacheMu.Lock()
				if cached, ok := thumbCache[cacheKey]; ok {
					thumbCacheMu.Unlock()
					req.resp <- thumbResp{dataURI: cached}
					continue
				}
				thumbCacheMu.Unlock()

				uri, err := extractShellThumbnail(req.path, req.size)
				if err == nil && uri != "" {
					thumbCacheMu.Lock()
					if len(thumbCacheOrd) >= maxThumbCacheEntries {
						evict := thumbCacheOrd[0]
						thumbCacheOrd = thumbCacheOrd[1:]
						delete(thumbCache, evict)
					}
					thumbCache[cacheKey] = uri
					thumbCacheOrd = append(thumbCacheOrd, cacheKey)
					thumbCacheMu.Unlock()
				}
				req.resp <- thumbResp{dataURI: uri, err: err}
			}
		}()
	})
}

func isRemovableDrivePath(path string) bool {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return false
	}
	ptr, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return false
	}
	dt := windows.GetDriveType(ptr)
	return dt == windows.DRIVE_REMOVABLE || dt == windows.DRIVE_REMOTE
}

// GetThumbnail returns a base64 thumbnail data URI for photos, videos, and PDFs using
// Windows' native IShellItemImageFactory. Fails fast when the queue is full or the drive
// is busy transferring files so browsing never stalls the app or locks removable media.
func (a *App) GetThumbnail(path string, size int) (string, error) {
	clean := filepath.Clean(path)
	if blocked, reason := cleaner.IsAdminOnlyPath(clean); blocked && !a.isElevated() {
		return "", fmt.Errorf("ADMIN_REQUIRED: %s", reason)
	}
	ext := strings.ToLower(filepath.Ext(clean))
	isImg := thumbImageExts[ext]
	isHeavy := thumbHeavyExts[ext]
	if !isImg && !isHeavy {
		return "", nil
	}
	// Never compete with an active transfer on the same drive.
	if a.isVolumeBusy(clean) {
		return "", nil
	}
	// Skip heavy video/PDF shell handlers on removable USB or network drives to prevent locks/stalls.
	if isHeavy && isRemovableDrivePath(clean) {
		return "", nil
	}
	if size <= 0 || size > 512 {
		size = 256
	}

	// Fast prefix hit check (without blocking on os.Stat in the IPC handler).
	a.startThumbWorkers()
	respCh := make(chan thumbResp, 1)
	req := thumbReq{
		path: clean,
		ext:  ext,
		size: size,
		gen:  thumbGen.Load(),
		resp: respCh,
	}
	// Non-blocking enqueue: drop gracefully to crisp icon instead of pinning Wails RPC workers.
	select {
	case thumbQueue <- req:
	default:
		return "", nil
	}
	res := <-respCh
	if res.err != nil || res.dataURI == "" {
		return "", nil
	}
	return res.dataURI, nil
}

func extractShellThumbnail(path string, size int) (string, error) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	var factoryRaw unsafe.Pointer
	hr, _, _ := procSHCreateItemFromParsingName.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		uintptr(unsafe.Pointer(&iidIShellItemImageFactory)),
		uintptr(unsafe.Pointer(&factoryRaw)),
	)
	if int32(hr) < 0 || factoryRaw == nil {
		return "", fmt.Errorf("SHCreateItemFromParsingName failed: 0x%x", uint32(hr))
	}
	factoryPtr := uintptr(factoryRaw)
	factory := (*iShellItemImageFactory)(factoryRaw)
	defer func() {
		_, _, _ = syscall.SyscallN(factory.vtbl.Release, factoryPtr)
	}()

	// On 64-bit Windows, SIZE{cx, cy int32} is packed into a single 64-bit value.
	packedSize := uintptr(uint64(uint32(int32(size))) | (uint64(uint32(int32(size))) << 32))
	var hbm uintptr
	hr, _, _ = syscall.SyscallN(
		factory.vtbl.GetImage,
		factoryPtr,
		packedSize,
		uintptr(siigbfThumbnailOnly|siigbfBiggerSizeOK),
		uintptr(unsafe.Pointer(&hbm)),
	)
	if int32(hr) < 0 || hbm == 0 {
		return "", fmt.Errorf("GetImage failed: 0x%x", uint32(hr))
	}
	defer func() {
		_, _, _ = procDeleteObject.Call(hbm)
	}()

	return hbitmapToDataURI(hbm)
}

func hbitmapToDataURI(hbm uintptr) (string, error) {
	var bm winBitmap
	r, _, _ := procGetObjectW.Call(hbm, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if r == 0 || bm.bmWidth <= 0 || bm.bmHeight <= 0 {
		return "", fmt.Errorf("GetObjectW failed")
	}
	w, h := int(bm.bmWidth), int(bm.bmHeight)

	hdc, _, _ := procCreateCompatibleDC.Call(0)
	if hdc == 0 {
		return "", fmt.Errorf("CreateCompatibleDC failed")
	}
	defer func() {
		_, _, _ = procDeleteDC.Call(hdc)
	}()

	bih := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(w),
		biHeight:      -int32(h), // top-down DIB
		biPlanes:      1,
		biBitCount:    32,
		biCompression: biRGB,
	}

	pixels := make([]byte, w*h*4)
	lines, _, _ := procGetDIBits.Call(
		hdc,
		hbm,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&bih)),
		dibRGBColors,
	)
	if lines == 0 {
		return "", fmt.Errorf("GetDIBits failed")
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	hasTransparent := false
	hasOpaque := false
	for i := 0; i < w*h*4; i += 4 {
		a := pixels[i+3]
		if a == 0 {
			hasTransparent = true
		} else if a < 255 {
			hasTransparent = true
			hasOpaque = true
		} else {
			hasOpaque = true
		}
	}
	// Classic Win32 32-bit BI_RGB quirk: some codecs leave every alpha byte at 0 for opaque images.
	useAlpha := hasTransparent && hasOpaque

	for y := 0; y < h; y++ {
		rowOff := y * w * 4
		for x := 0; x < w; x++ {
			i := rowOff + x*4
			b, g, rCol, a := pixels[i], pixels[i+1], pixels[i+2], pixels[i+3]
			if !useAlpha {
				a = 255
			}
			img.SetRGBA(x, y, color.RGBA{R: rCol, G: g, B: b, A: a})
		}
	}

	var buf bytes.Buffer
	if useAlpha {
		if err := png.Encode(&buf, img); err != nil {
			return "", err
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

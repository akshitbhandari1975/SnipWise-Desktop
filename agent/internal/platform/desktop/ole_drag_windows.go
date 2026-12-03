//go:build windows

package desktop

// OLE drag source, hand-rolled on the lazy-proc + syscall.NewCallback
// discipline already used by the tray, toast and hotkey code in this package:
// no new dependency, no cgo, no clipboard involvement.
//
// Why: WebView2 will not forward page content drags to the OS (tracked in
// WebView2Feedback #2313 and microsoft-ui-xaml #10576; community testing on
// Runtime 144 in early 2026 confirms a host-owned COM drag works in and out
// of the webview). So the originating window's message-loop thread owns a modal DoDragDrop
// whose IDataObject offers the formats listed in docs/SUPASTE-PARITY-PLAN.md.
// The embedded page only requests a drag for one snip id; payload bytes come
// from the local store reader.
//
// Security posture: nothing here reads or writes the session clipboard, so
// the capture guards in capture.go are structurally unaffected. The temp
// drop file lives in the user's private profile temp and is removed on the
// next drag's start.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/snipwise/agent/internal/platform"
)

var (
	ole32               = syscall.NewLazyDLL("ole32.dll")
	oleInitializeProc   = ole32.NewProc("OleInitialize")
	oleUninitializeProc = ole32.NewProc("OleUninitialize")
	doDragDropProc      = ole32.NewProc("DoDragDrop")
	releaseStgMedium    = ole32.NewProc("ReleaseStgMedium")
	coCreateInstance    = ole32.NewProc("CoCreateInstance")
	registerFormat      = user32.NewProc("RegisterClipboardFormatW")
	globalAllocProc     = kernel32.NewProc("GlobalAlloc")
	globalLockProc      = kernel32.NewProc("GlobalLock")
	globalUnlockProc    = kernel32.NewProc("GlobalUnlock")
	globalFreeProc      = kernel32.NewProc("GlobalFree")
	globalSizeProc      = kernel32.NewProc("GlobalSize")
	copyImageProc       = user32.NewProc("CopyImage")

	gdi32          = syscall.NewLazyDLL("gdi32.dll")
	createDIBSect  = gdi32.NewProc("CreateDIBSection")
	deleteObjectPr = gdi32.NewProc("DeleteObject")
)

const (
	cfDib         = 8
	cfUnicode     = 13
	cfHDrop       = 15
	cfDibV5       = 17
	tymedHGlobal  = 1
	tymedIStream  = 4
	tymedGDI      = 16
	aspectContent = 1
	datadirGet    = 1
	gmemMoveable  = 2
	effectCopy    = 1 // DROPEFFECT_COPY; 2 is DROPEFFECT_MOVE.

	oleOK          = 0x00000000
	oleFalse       = 0x00000001
	oleNotImpl     = 0x80004001
	oleNoInterface = 0x80004002
	olePointer     = 0x80004003
	oleOutOfMemory = 0x8007000E
	oleInputArgs   = 0x80070057
	sameFormatEtc  = 0x00040003 // DATA_S_SAMEFORMATETC

	// winerror.h. These were once shifted by one, so GiveFeedback's "use
	// default cursors" answer read as DRAGDROP_S_DROP and every drag ended
	// on its first poll.
	dropDrop    = 0x00040100 // DRAGDROP_S_DROP
	dropCancel  = 0x00040101 // DRAGDROP_S_CANCEL
	dropDefault = 0x00040102 // DRAGDROP_S_USEDEFAULTCURSORS

	dvFormatEtc       = 0x80040064
	adviseUnsupported = 0x80040003
	noConnection      = 0x80040004

	mkLeftButton  = 0x0001
	mkRightButton = 0x0002
)

var (
	iidUnknown     = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidDataObject  = windows.GUID{Data1: 0x0000010E, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidEnumFormats = windows.GUID{Data1: 0x00000103, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidDropSource  = windows.GUID{Data1: 0x00000121, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	// CLSID_DragDropHelper/IID_IDragSourceHelper: the shell's drag-image
	// manager. feeding our data object to it is what renders the reference
	// apps' thumbnail-plus-badge ghost instead of a bare cursor.
	clsidDragDropHelper = windows.GUID{Data1: 0x4657278A, Data2: 0x411B, Data3: 0x11D2, Data4: [8]byte{0x83, 0x9A, 0x00, 0xC0, 0x4F, 0xD9, 0x18, 0xD0}}
	iidDragSourceHelper = windows.GUID{Data1: 0xDE5BF786, Data2: 0x477A, Data3: 0x11D2, Data4: [8]byte{0x83, 0x9D, 0x00, 0xC0, 0x4F, 0xD9, 0x18, 0xD0}}
)

// FORMATETC is 32 bytes on x64: CLIPFORMAT, DVTARGETDEVICE*, dwAspect,
// lindex, tymed. STGMEDIUM is 24 bytes for the HGLOBAL case. Their field
// order and padding are load-bearing COM ABI (objidl.h).
type formatEtc struct {
	cfFormat uint16
	_        [6]byte
	device   uintptr
	aspect   uint32
	lindex   int32
	tymed    uint32
}

type stgMedium struct {
	tymed         uint32
	_             uint32
	value         uintptr
	unkForRelease uintptr
}

type dropFiles struct {
	size   uint32
	point  [2]int32
	fNC    uint32
	isWide uint32
}

// The wire structs above must match the Windows ABI exactly; these references
// fail the build on a wrong field layout and keep the ABI structs themselves
// lint-referenced. FORMATETC is 32 bytes on x86-64, STGMEDIUM 24, DROPFILES 20.
var (
	_ = [unsafe.Offsetof((*formatEtc)(nil).device) - 8]struct{}{}
	_ = [unsafe.Offsetof((*formatEtc)(nil).aspect) - 16]struct{}{}
	_ = [unsafe.Offsetof((*formatEtc)(nil).tymed) - 24]struct{}{}
	_ = [unsafe.Sizeof(formatEtc{}) - 32]struct{}{}
	_ = [unsafe.Offsetof((*stgMedium)(nil).unkForRelease) - 16]struct{}{}
	_ = [unsafe.Offsetof((*dropFiles)(nil).size) - 0]struct{}{}
	_ = [unsafe.Offsetof((*dropFiles)(nil).point) - 4]struct{}{}
	_ = [unsafe.Offsetof((*dropFiles)(nil).fNC) - 12]struct{}{}
	_ = [unsafe.Offsetof((*dropFiles)(nil).isWide) - 16]struct{}{}
)

type dragFormat struct {
	id   uint16
	data []byte
}

// COM objects. Every struct starts with the interface pointer's vtable slot,
// which is what OLE receives; refs is atomic because drop targets may release
// interfaces from their own threads. Each object knows its drag state, so a
// callback answers for the drag it belongs to even while that drag is only
// being prepared (the ghost helper writes through SetData before DoDragDrop).
type dragObject struct {
	vt   uintptr
	refs uint32
}

type dataObject struct {
	dragObject
	owner *dragState
}

type dropSource struct {
	dragObject
	owner      *dragState
	lastEffect uint32
}

type formatEnum struct {
	dragObject
	owner   *dragState
	formats []*formatEtc
	index   int
}

// dragState pins every COM object one drag can reach for its lifetime —
// neither OLE nor the collector must be able to orphan them mid-drag. It is
// replaced on the next drag, which is also the temp-file and helper-format
// cleanup point.
type dragState struct {
	dataObject   *dataObject
	source       *dropSource
	baseFormats  []*formatEtc
	payloads     map[uint16][]byte
	extraBytes   map[uint16][]byte // formats the shell helper pushed via SetData
	extraStreams map[uint16]uintptr
	extraBitmaps map[uint16]uintptr
	extraFormats map[uint16]*formatEtc
	clones       []*formatEnum // pins every IEnumFORMATETC handed out
	dropFile     string
	ghostReady   bool
}

var (
	dragMutex    sync.Mutex // gates activeDrag, retiredDrags, lastDropPath
	activeDrag   *dragState
	retiredDrags []*dragState
	lastDropPath string

	dataObjectVT [12]uintptr
	enumVT       [7]uintptr
	dropSourceVT [5]uintptr
	vtablesOnce  sync.Once
)

func buildVtables() {
	vtablesOnce.Do(func() {
		dataObjectVT = [12]uintptr{
			syscall.NewCallback(dataObjectQueryInterface),
			syscall.NewCallback(dataObjectAddRef),
			syscall.NewCallback(dataObjectRelease),
			syscall.NewCallback(dataObjectGetData),
			syscall.NewCallback(dataObjectGetDataHere),
			syscall.NewCallback(dataObjectQueryGetData),
			syscall.NewCallback(dataObjectCanonical),
			syscall.NewCallback(dataObjectSetData),
			syscall.NewCallback(dataObjectEnumFormatEtc),
			syscall.NewCallback(dataObjectDAdvise),
			syscall.NewCallback(dataObjectDUnadvise),
			syscall.NewCallback(dataObjectEnumDAdvise),
		}
		enumVT = [7]uintptr{
			syscall.NewCallback(enumQueryInterface),
			syscall.NewCallback(enumAddRef),
			syscall.NewCallback(enumRelease),
			syscall.NewCallback(enumNext),
			syscall.NewCallback(enumSkip),
			syscall.NewCallback(enumReset),
			syscall.NewCallback(enumClone),
		}
		dropSourceVT = [5]uintptr{
			syscall.NewCallback(sourceQueryInterface),
			syscall.NewCallback(sourceAddRef),
			syscall.NewCallback(sourceRelease),
			syscall.NewCallback(sourceQueryContinue),
			syscall.NewCallback(sourceGiveFeedback),
		}
	})
}

// formatID lazily registers any clipboard-format name and memoizes it for the
// process lifetime; the drag payloads and tests share this registry.
func formatID(name string) uint16 {
	formatRegistryOnce.mu.Lock()
	defer formatRegistryOnce.mu.Unlock()
	if id, ok := formatRegistryOnce.ids[name]; ok {
		return id
	}
	id := uint16(0)
	if pointer, err := windows.UTF16PtrFromString(name); err == nil {
		value, _, _ := registerFormat.Call(uintptr(unsafe.Pointer(pointer)))
		id = uint16(value)
	}
	formatRegistryOnce.ids[name] = id
	return id
}

var formatRegistryOnce = struct {
	mu  sync.Mutex
	ids map[string]uint16
}{ids: map[string]uint16{}}

// initOLEThread balances every successful OleInitialize with OleUninitialize.
// Dashboard windows may close and reopen on a reused Windows thread ID, so a
// process-wide cache keyed by thread ID would incorrectly skip initialization.
func initOLEThread() error {
	result, _, _ := oleInitializeProc.Call(0)
	if uint32(result) != oleOK && uint32(result) != oleFalse {
		return fmt.Errorf("desktop: OleInitialize failed: 0x%08x", uint32(result))
	}
	return nil
}

// runSnipDrag runs on the source window's thread and blocks in the OLE drag loop
// until the drag finishes. It never touches the clipboard.
func runSnipDrag(payload platform.DragPayload) error { return runSnipDragWithButton(payload, false) }

func runSnipDragHeld(payload platform.DragPayload) error { return runSnipDragWithButton(payload, true) }

func runSnipDragWithButton(payload platform.DragPayload, requireHeld bool) error {
	if payload.Kind == platform.DragImage && len(payload.PNG) == 0 {
		return errors.New("desktop: image drag carries no asset")
	}
	if payload.Kind != platform.DragImage && payload.Text == "" {
		return errors.New("desktop: drag carries no content")
	}
	if requireHeld && !physicalButtonDown() {
		return nil
	}
	slog.Info("snip drag starting")
	if err := initOLEThread(); err != nil {
		return err
	}
	defer oleUninitializeProc.Call()

	buildVtables()
	state, err := prepareDrag(payload)
	if err != nil {
		slog.Warn("snip drag payload rejected", slog.Any("err", err))
		return err
	}
	// Loading an image and writing its drop file can outlive a quick gesture.
	// Never begin OLE after the user has already released the button.
	if requireHeld && !physicalButtonDown() {
		return nil
	}
	_ = [unsafe.Offsetof((*dataObject)(nil).owner) - 8]struct{}{}
	_ = [unsafe.Offsetof((*formatEnum)(nil).owner) - 8]struct{}{}
	_ = [unsafe.Offsetof((*shDragImage)(nil).size) - 0]struct{}{}
	_ = [unsafe.Offsetof((*shDragImage)(nil).offset) - 8]struct{}{}
	_ = [unsafe.Offsetof((*shDragImage)(nil).bitmap) - 16]struct{}{}
	_ = [unsafe.Sizeof(shDragImage{}) - 32]struct{}{}
	dragMutex.Lock()
	if activeDrag != nil {
		// The previous state stays reachable so OLE can never be handed a
		// dangling pointer while it still holds interface refs. The list is
		// capped FIFO; OLE releases its refs before the next drags complete.
		retiredDrags = append(retiredDrags, activeDrag)
		if len(retiredDrags) > 8 {
			for _, stream := range retiredDrags[0].extraStreams {
				comReleaseInterface(stream)
			}
			for _, bitmap := range retiredDrags[0].extraBitmaps {
				deleteObjectPr.Call(bitmap)
			}
			retiredDrags = retiredDrags[len(retiredDrags)-8:]
		}
	}
	activeDrag = state
	dragMutex.Unlock()

	var effects uint32
	result, _, _ := doDragDropProc.Call(
		uintptr(unsafe.Pointer(state.dataObject)),
		uintptr(unsafe.Pointer(state.source)),
		effectCopy,
		uintptr(unsafe.Pointer(&effects)),
	)
	status := uint32(result)
	// Any success HRESULT ends the loop normally. Windows can surface the last
	// source feedback code (DRAGDROP_S_USEDEFAULTCURSORS) on an early cancel.
	if status&0x80000000 != 0 {
		err := fmt.Errorf("desktop: DoDragDrop failed: 0x%08x", status)
		slog.Warn("snip drag failed", slog.Any("err", err))
		return err
	}
	// Stage names and result codes only: nothing content-bearing is logged.
	slog.Info("snip drag finished",
		"status", strconv.FormatUint(uint64(status), 16),
		"effects", effects,
		"ghost", state.ghostReady,
		"formats", len(state.baseFormats)+len(state.extraFormats))
	return nil
}

func prepareDrag(payload platform.DragPayload) (*dragState, error) {
	var formatData []dragFormat
	dropFile := ""
	if payload.Kind == platform.DragImage {
		dib := pngToDIB(payload.PNG)
		if len(dib) == 0 {
			return nil, errors.New("desktop: image drag carries invalid PNG data")
		}
		path, err := writeDropFile(payload.PNG, payload.FileName)
		if err != nil {
			return nil, err
		}
		dropFile = path
		formatData = append(formatData,
			dragFormat{formatID("PNG"), payload.PNG},
			dragFormat{cfDibV5, dibToDIBV5(dib)},
			dragFormat{cfDib, dib},
			dragFormat{cfHDrop, hdropBytes(path)},
			dragFormat{formatID("Preferred DropEffect"), copyFlagBytes()},
		)
	} else {
		formatData = append(formatData, dragFormat{cfUnicode, utf16Bytes(payload.Text)})
		if payload.Kind == platform.DragLink {
			formatData = append(formatData, dragFormat{formatID("UniformResourceLocator"), []byte(payload.Text + "\x00")})
		}
	}

	if payload.InternalID != "" {
		formatData = append(formatData, dragFormat{formatID(chromiumCustomFormat), chromiumCustomData(map[string]string{snipIDMime: payload.InternalID})})
	}

	entries := make([]*formatEtc, 0, len(formatData))
	payloadMap := make(map[uint16][]byte, len(formatData))
	seen := make(map[uint16]bool, len(formatData))
	for _, format := range formatData {
		if format.id == 0 || seen[format.id] {
			continue
		}
		seen[format.id] = true
		entries = append(entries, &formatEtc{cfFormat: format.id, aspect: aspectContent, lindex: -1, tymed: tymedHGlobal})
		payloadMap[format.id] = format.data
	}
	if len(entries) == 0 {
		return nil, errors.New("desktop: no drag formats could be registered")
	}

	state := &dragState{
		baseFormats:  entries,
		payloads:     payloadMap,
		extraBytes:   map[uint16][]byte{},
		extraStreams: map[uint16]uintptr{},
		extraBitmaps: map[uint16]uintptr{},
		extraFormats: map[uint16]*formatEtc{},
		dropFile:     dropFile,
	}
	state.dataObject = &dataObject{owner: state}
	state.source = &dropSource{owner: state}
	state.dataObject.vt = uintptr(unsafe.Pointer(&dataObjectVT[0]))
	state.source.vt = uintptr(unsafe.Pointer(&dropSourceVT[0]))
	// One ref each for the DoDragDrop duration; Release never frees, so the
	// count merely records how many interface lives are open.
	state.dataObject.refs = 1
	state.source.refs = 1
	state.ghostReady = attachDragGhost(state, payload)
	return state, nil
}

// Chromium (and so WebView2) exposes web DataTransfer custom types on Windows
// through this registered format, as a base::Pickle of UTF-16 type/value pairs.
const (
	chromiumCustomFormat = "Chromium Web Custom MIME Data Format"
	snipIDMime           = "application/x-snipwise-snip-id"
)

func chromiumCustomData(values map[string]string) []byte {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(keys)))
	writeString16 := func(v string) {
		units := utf16.Encode([]rune(v))
		body = binary.LittleEndian.AppendUint32(body, uint32(len(units)))
		for _, unit := range units {
			body = binary.LittleEndian.AppendUint16(body, unit)
		}
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	for _, key := range keys {
		writeString16(key)
		writeString16(values[key])
	}
	out := binary.LittleEndian.AppendUint32(make([]byte, 0, 4+len(body)), uint32(len(body)))
	return append(out, body...)
}

func writeDropFile(pngBytes []byte, title string) (string, error) {
	// Each drop gets its own folder so the file can carry the clip's name.
	// Browsers and web apps may read a dropped file a moment after the drop,
	// so old drops are swept by age instead of being deleted on the next drag.
	root := filepath.Join(os.TempDir(), "SnipWise-drag")
	sweepDropFiles(root, 30*time.Minute)
	dir := filepath.Join(root, strconv.FormatInt(time.Now().UnixNano(), 36))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("desktop: temp drag dir: %w", err)
	}
	name := filepath.Join(dir, dropFileName(title)+".png")
	if err := os.WriteFile(name, pngBytes, 0o600); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("desktop: temp drag file: %w", err)
	}
	recordDropFile(name)
	return name, nil
}

// dropFileName keeps a readable, Windows-safe file name.
func dropFileName(title string) string {
	var b []rune
	for _, r := range title {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			continue
		}
		b = append(b, r)
		if len(b) >= 60 {
			break
		}
	}
	name := strings.Trim(strings.TrimSpace(string(b)), ".")
	if name == "" {
		return "SnipWise image"
	}
	return name
}

func sweepDropFiles(root string, maxAge time.Duration) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && time.Since(info.ModTime()) > maxAge {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

func pngToDIB(pngBytes []byte) []byte {
	source, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil
	}
	bounds := source.Bounds()
	canvas, ok := source.(*image.NRGBA)
	if !ok || canvas.Rect != bounds {
		canvas = image.NewNRGBA(bounds)
		draw.Draw(canvas, bounds, source, bounds.Min, draw.Src)
	}
	width, height := bounds.Dx(), bounds.Dy()
	// CF_DIB with BI_RGB/32bpp stores pixels in BGRA byte order. NRGBA is
	// RGBA, so passing its bytes through swaps red and blue in drop targets.
	pixels := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			sourceOffset := canvas.PixOffset(bounds.Min.X+x, bounds.Min.Y+y)
			targetOffset := (y*width + x) * 4
			pixels[targetOffset] = canvas.Pix[sourceOffset+2]
			pixels[targetOffset+1] = canvas.Pix[sourceOffset+1]
			pixels[targetOffset+2] = canvas.Pix[sourceOffset]
			pixels[targetOffset+3] = canvas.Pix[sourceOffset+3]
		}
	}
	return append(dibHeader(width, -height), pixels...)
}

// CF_DIBV5 carries explicit channel masks, including alpha. Editors that
// support it can place transparent PNGs as images; CF_DIB and CF_HDROP remain
// available to older editors and Explorer.
func dibToDIBV5(dib []byte) []byte {
	if len(dib) < 40 {
		return nil
	}
	header := make([]byte, 124)
	binary.LittleEndian.PutUint32(header[0:], 124)
	copy(header[4:16], dib[4:16])                 // width, top-down height, planes, bit depth
	binary.LittleEndian.PutUint32(header[16:], 3) // BI_BITFIELDS
	binary.LittleEndian.PutUint32(header[20:], uint32(len(dib)-40))
	binary.LittleEndian.PutUint32(header[40:], 0x00ff0000) // red
	binary.LittleEndian.PutUint32(header[44:], 0x0000ff00) // green
	binary.LittleEndian.PutUint32(header[48:], 0x000000ff) // blue
	binary.LittleEndian.PutUint32(header[52:], 0xff000000) // alpha
	binary.LittleEndian.PutUint32(header[56:], 0x73524742) // LCS_sRGB
	return append(header, dib[40:]...)
}

func dibHeader(width, biHeight int) []byte {
	header := make([]byte, 40)
	binary.LittleEndian.PutUint32(header[0:], 40)
	binary.LittleEndian.PutUint32(header[4:], uint32(width))
	binary.LittleEndian.PutUint32(header[8:], uint32(int32(biHeight)))
	binary.LittleEndian.PutUint16(header[12:], 1)
	binary.LittleEndian.PutUint16(header[14:], 32)
	return header
}

func utf16Bytes(value string) []byte {
	units := utf16.Encode([]rune(value))
	out := make([]byte, 2*len(units)+2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(out[2*i:], unit)
	}
	return out
}

func hdropBytes(path string) []byte {
	header := make([]byte, 20)
	binary.LittleEndian.PutUint32(header[0:], 20)
	binary.LittleEndian.PutUint32(header[16:], 1)
	// The file list is double-null terminated: the path's own terminator plus
	// an empty string. Without it, targets read past the end and see extra
	// junk "files" (Edge reported three entries for one image).
	return append(append(header, utf16Bytes(path)...), 0, 0)
}

func copyFlagBytes() []byte {
	flag := make([]byte, 4)
	binary.LittleEndian.PutUint32(flag, effectCopy)
	return flag
}

// ---------------------------------------------------------------------------
// Drag visual. The reference apps show a scaled thumbnail with a green copy
// badge while anything is dragged; the shell paints that ghost from the data
// object itself, so the native side registers an image through
// IDragSourceHelper::SetDragImage before the drag loop opens. Everything is
// drawn into an NRGBA canvas in Go and handed over as a 32bpp DIB.

const (
	ghostSize     = 112
	ghostThumb    = 96
	ghostHotspotX = 88 // the copy badge center; the cursor sits on it
	ghostHotspotY = 88
)

func attachDragGhost(state *dragState, payload platform.DragPayload) bool {
	helper := coCreateDragHelper()
	if helper == 0 {
		slog.Warn("drag ghost unavailable", "stage", "create helper")
		return false
	}
	bitmap := renderDragGhost(payload)
	if bitmap == 0 {
		slog.Warn("drag ghost unavailable", "stage", "render bitmap")
		comReleaseInterface(helper)
		return false
	}
	// SHDRAGIMAGE: SIZE, POINT, HBITMAP, COLORREF — 32 bytes on x64. The offset the
	// cursor carries is the copy badge center, so the ghost reads like the
	// reference apps' drag.
	dragImage := shDragImage{
		size:     point{X: ghostSize, Y: ghostSize},
		offset:   point{X: ghostHotspotX, Y: ghostHotspotY},
		bitmap:   bitmap,
		colorKey: 0xffffffff, // preserve the bitmap's alpha, including black pixels
	}
	hr := comCall(helper, 3, // IDragSourceHelper::InitializeFromBitmap
		uintptr(unsafe.Pointer(&dragImage)),
		uintptr(unsafe.Pointer(state.dataObject)))
	if uint32(hr) != oleOK {
		slog.Warn("drag ghost unavailable", "stage", "initialize bitmap", "hr", strconv.FormatUint(uint64(uint32(hr)), 16))
		deleteObjectPr.Call(bitmap)
	}
	// On success the shell drag-image helper owns the HBITMAP.
	comReleaseInterface(helper)
	return uint32(hr) == oleOK
}

// coCreateDragHelper instantiates the shell drag-image manager. CoCreateInstance
// returns an HRESULT, not the interface: the pointer lands in the ppv slot, so
// it must be read out of the storage word.
func coCreateDragHelper() uintptr {
	var helper uintptr
	hresult, _, _ := coCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidDragDropHelper)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidDragSourceHelper)),
		uintptr(unsafe.Pointer(&helper)),
	)
	if uint32(hresult) != oleOK {
		return 0
	}
	return helper
}

// dragPoint reuses the runtime layout of a two-field struct the syscall ABI
// passes by reference.
type sliceHeader struct {
	Data uintptr
	Len  int
	Cap  int
}

func vtableOf(object uintptr) []uintptr {
	if object == 0 {
		return nil
	}
	vtable := *(*uintptr)(unsafe.Pointer(object))
	if vtable == 0 {
		return nil
	}
	return *(*[]uintptr)(unsafe.Pointer(&sliceHeader{
		Data: vtable,
		Len:  12,
		Cap:  12,
	}))
}

func comCall(object uintptr, slot int, a, b uintptr) uintptr {
	vtable := vtableOf(object)
	if len(vtable) <= slot {
		return uintptr(oleNotImpl)
	}
	// COM methods report failure through the returned HRESULT, not a Go
	// error; the safe-call wrapper converts it at the boundary.
	result, _, _ := syscall.SyscallN(vtable[slot], object, a, b) //nolint:errcheck // syscall.SyscallN surfaces an Errno the COM vtable never sets; the return value is the HRESULT we act on
	return result
}

func comReleaseInterface(object uintptr) {
	if object != 0 {
		comCall(object, 2, 0, 0)
	}
}

type shDragImage struct {
	size     point
	offset   point
	bitmap   uintptr // HBITMAP, 32bpp
	colorKey uint32
}

func renderDragGhost(payload platform.DragPayload) uintptr {
	canvas := image.NewNRGBA(image.Rect(0, 0, ghostSize, ghostSize))
	if payload.Kind == platform.DragImage {
		thumbnail := boxResize(decodePNG(payload.PNG), ghostThumb, ghostThumb)
		if thumbnail != nil {
			paintRoundedThumbnail(canvas, thumbnail, 0, (ghostSize-ghostThumb)/2, 14)
		} else {
			paintGhostChip(canvas)
		}
	} else {
		paintGhostChip(canvas)
	}
	paintCopyBadge(canvas, ghostHotspotX, ghostHotspotY)
	return bitmapFromCanvas(canvas)
}

func decodePNG(pngBytes []byte) *image.NRGBA {
	source, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil
	}
	if canvas, ok := source.(*image.NRGBA); ok && canvas.Rect == source.Bounds() {
		return canvas
	}
	canvas := image.NewNRGBA(source.Bounds())
	draw.Draw(canvas, canvas.Rect, source, source.Bounds().Min, draw.Src)
	return canvas
}

// boxResize averages source blocks while shrinking (the only direction the
// capture path needs), and falls back to nearest-neighbor when growing.
func boxResize(source *image.NRGBA, width, height int) *image.NRGBA {
	if source == nil || width <= 0 || height <= 0 {
		return nil
	}
	bounds := source.Bounds()
	if bounds.Dx() == 0 || bounds.Dy() == 0 {
		return nil
	}
	target := image.NewNRGBA(image.Rect(0, 0, width, height))
	scaleX, scaleY := float64(bounds.Dx())/float64(width), float64(bounds.Dy())/float64(height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			x0, y0 := bounds.Min.X+int(float64(x)*scaleX), bounds.Min.Y+int(float64(y)*scaleY)
			x1, y1 := bounds.Min.X+int(float64(x+1)*scaleX), bounds.Min.Y+int(float64(y+1)*scaleY)
			if scaleX <= 1 && scaleY <= 1 {
				r, g, b, a := source.At(x0, y0).RGBA()
				i := target.PixOffset(x, y)
				target.Pix[i], target.Pix[i+1], target.Pix[i+2], target.Pix[i+3] = uint8(r>>8), uint8(g>>8), uint8(b>>8), uint8(a>>8)
				continue
			}
			if x1 <= x0 || x1 > bounds.Max.X {
				x1 = x0 + 1
			}
			if y1 <= y0 || y1 > bounds.Max.Y {
				y1 = y0 + 1
			}
			var sum, count uint64
			var rr, gg, bb uint64
			for sy := y0; sy < y1; sy++ {
				row := source.Pix[source.PixOffset(x0, sy):]
				for sx := x0; sx < x1; sx++ {
					alpha := uint64(row[(sx-x0)*4+3])
					rr += uint64(row[(sx-x0)*4+0]) * alpha
					gg += uint64(row[(sx-x0)*4+1]) * alpha
					bb += uint64(row[(sx-x0)*4+2]) * alpha
					sum += alpha
					count++
				}
			}
			i := target.PixOffset(x, y)
			if sum == 0 {
				target.Pix[i+3] = 0
				continue
			}
			target.Pix[i] = uint8(rr / sum)
			target.Pix[i+1] = uint8(gg / sum)
			target.Pix[i+2] = uint8(bb / sum)
			target.Pix[i+3] = uint8(sum / count)
		}
	}
	return target
}

func paintRoundedThumbnail(canvas *image.NRGBA, thumbnail *image.NRGBA, x, y, radius int) {
	for dy := 0; dy < ghostThumb && y+dy < canvas.Rect.Dy(); dy++ {
		for dx := 0; dx < ghostThumb && x+dx < canvas.Rect.Dx(); dx++ {
			if !insideRoundedRect(x+dx-x, y+dy-y, dx+1, dy+1, radius) {
				continue
			}
			i, j := canvas.PixOffset(x+dx, y+dy), thumbnail.PixOffset(dx, dy)
			weight := thumbnail.Pix[j+3]
			canvas.Pix[i] = blendChannel(canvas.Pix[i], thumbnail.Pix[j], weight)
			canvas.Pix[i+1] = blendChannel(canvas.Pix[i+1], thumbnail.Pix[j+1], weight)
			canvas.Pix[i+2] = blendChannel(canvas.Pix[i+2], thumbnail.Pix[j+2], weight)
			canvas.Pix[i+3] = maxAlpha(canvas.Pix[i+3], weight)
		}
	}
}

func insideRoundedRect(x, y, width, height, radius int) bool {
	if x < 0 || y < 0 || x >= width || y >= height {
		return false
	}
	cx, cy := radius, radius
	if x > width-radius {
		cx = width - radius
	}
	if y > height-radius {
		cy = height - radius
	}
	if cx-radius > x || x > cx {
		return true
	}
	if cy-radius > y || y > cy {
		return true
	}
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= radius*radius
}

func paintGhostChip(canvas *image.NRGBA) {
	const x0, y0, x1, y1, radius = 8, 28, 104, 84, 14
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := canvas.PixOffset(x, y)
			if !insideRoundedRect(x-x0, y-y0, x1-x0, y1-y0, radius) {
				continue
			}
			canvas.Pix[i], canvas.Pix[i+1], canvas.Pix[i+2], canvas.Pix[i+3] = 251, 243, 230, 255
			edge := x < x0+2 || x >= x1-2 || y < y0+2 || y >= y1-2
			if edge {
				canvas.Pix[i], canvas.Pix[i+1], canvas.Pix[i+2] = 226, 214, 196
			}
		}
	}
}

func paintCopyBadge(canvas *image.NRGBA, cx, cy int) {
	const radius = 24
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if dx*dx+dy*dy > radius*radius {
				continue
			}
			x, y := cx+dx, cy+dy
			if x < 0 || y < 0 || x >= canvas.Rect.Dx() || y >= canvas.Rect.Dy() {
				continue
			}
			i := canvas.PixOffset(x, y)
			canvas.Pix[i], canvas.Pix[i+1], canvas.Pix[i+2], canvas.Pix[i+3] = 34, 197, 94, 255
		}
	}
	const arm = 11
	for dy := -3; dy <= 3; dy++ {
		for dx := -arm; dx <= arm; dx++ {
			setGhostBadgePixel(canvas, cx+dx, cy+dy)
			setGhostBadgePixel(canvas, cx+dy, cy+dx)
		}
	}
}

func setGhostBadgePixel(canvas *image.NRGBA, x, y int) {
	if x < 0 || y < 0 || x >= canvas.Rect.Dx() || y >= canvas.Rect.Dy() {
		return
	}
	i := canvas.PixOffset(x, y)
	if uint32(canvas.Pix[i+3]) > 200 {
		canvas.Pix[i], canvas.Pix[i+1], canvas.Pix[i+2] = 255, 255, 255
	}
}

func blendChannel(base, source, weight uint8) uint8 {
	w := uint32(weight)
	return uint8((uint32(base)*(0xFF-w) + uint32(source)*w + 0x7F) / 0xFF)
}

func maxAlpha(current, candidate uint8) uint8 {
	if candidate > current {
		return candidate
	}
	return current
}

// bitmapFromCanvas packs straight-alpha BGRA pixels into a top-down 32bpp DIB.
// IDragSourceHelper multiplies RGB by alpha itself when attaching the ghost.
func bitmapFromCanvas(canvas *image.NRGBA) uintptr {
	width, height := canvas.Rect.Dx(), canvas.Rect.Dy()
	pixels := make([]byte, width*height*4)
	for i := 0; i+3 < len(pixels); i += 4 {
		pixels[i] = canvas.Pix[i+2]
		pixels[i+1] = canvas.Pix[i+1]
		pixels[i+2] = canvas.Pix[i]
		pixels[i+3] = canvas.Pix[i+3]
	}
	info := make([]byte, 44)
	binary.LittleEndian.PutUint32(info[0:], 40)
	binary.LittleEndian.PutUint32(info[4:], uint32(width))
	binary.LittleEndian.PutUint32(info[8:], uint32(int32(-height)))
	binary.LittleEndian.PutUint16(info[12:], 1)
	binary.LittleEndian.PutUint16(info[14:], 32)
	var bits uintptr
	handle, _, _ := createDIBSect.Call(0, uintptr(unsafe.Pointer(&info[0])), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if handle == 0 || bits == 0 {
		return 0
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(bits)), len(pixels)), pixels)
	return handle
}

// comThis turns the COM this-pointer back into the Go object behind it. The
// round-trip is sound: the object that produced the pointer is pinned for the
// drag's lifetime through activeDrag and retiredDrags, so no collection can
// create a dangling pointer between the vtable call and the conversion.
func comThis(this uintptr) *dragObject { return (*dragObject)(unsafe.Pointer(this)) }

func dataObjectQueryInterface(this uintptr, riid *windows.GUID, out *unsafe.Pointer) uintptr {
	return queryInterfaceFor(comThis(this), riid, out, iidDataObject)
}
func enumQueryInterface(this uintptr, riid *windows.GUID, out *unsafe.Pointer) uintptr {
	return queryInterfaceFor(comThis(this), riid, out, iidEnumFormats)
}
func sourceQueryInterface(this uintptr, riid *windows.GUID, out *unsafe.Pointer) uintptr {
	return queryInterfaceFor(comThis(this), riid, out, iidDropSource)
}

func queryInterfaceFor(object *dragObject, riid *windows.GUID, out *unsafe.Pointer, accepted windows.GUID) uintptr {
	if riid == nil || out == nil {
		return olePointer
	}
	if *riid == accepted || *riid == iidUnknown {
		*out = unsafe.Pointer(object)
		atomic.AddUint32(&object.refs, 1)
		return oleOK
	}
	*out = nil
	return oleNoInterface
}

func dataObjectAddRef(this uintptr) uintptr  { return uintptr(refsBump(comThis(this), 1)) }
func enumAddRef(this uintptr) uintptr        { return uintptr(refsBump(comThis(this), 1)) }
func sourceAddRef(this uintptr) uintptr      { return uintptr(refsBump(comThis(this), 1)) }
func dataObjectRelease(this uintptr) uintptr { return uintptr(refsBump(comThis(this), -1)) }
func enumRelease(this uintptr) uintptr       { return uintptr(refsBump(comThis(this), -1)) }
func sourceRelease(this uintptr) uintptr     { return uintptr(refsBump(comThis(this), -1)) }

func refsBump(object *dragObject, delta int32) uint32 {
	if delta > 0 {
		return atomic.AddUint32(&object.refs, 1)
	}
	return atomic.AddUint32(&object.refs, ^uint32(0))
	// At zero the object stays reachable through activeDrag until the next
	// drag replaces it, so no explicit teardown is needed.
}

func dataObjectGetData(this uintptr, format *formatEtc, medium *stgMedium) uintptr {
	object := (*dataObject)(unsafe.Pointer(comThis(this)))
	if format == nil || medium == nil || object == nil || object.owner == nil {
		return olePointer
	}
	if format.lindex != -1 {
		return dvFormatEtc
	}
	if format.tymed&tymedHGlobal != 0 {
		data, ok := object.owner.payloads[format.cfFormat]
		if !ok {
			data, ok = object.owner.extraBytes[format.cfFormat]
		}
		if ok {
			return makeGlobalMedium(data, medium)
		}
	}
	if format.tymed&tymedIStream != 0 {
		if stream := object.owner.extraStreams[format.cfFormat]; stream != 0 {
			comCall(stream, 1, 0, 0)
			*medium = stgMedium{tymed: tymedIStream, value: stream}
			return oleOK
		}
	}
	if format.tymed&tymedGDI != 0 {
		if bitmap := object.owner.extraBitmaps[format.cfFormat]; bitmap != 0 {
			clone, _, _ := copyImageProc.Call(bitmap, 0, 0, 0, 0x2000)
			if clone == 0 {
				return oleOutOfMemory
			}
			*medium = stgMedium{tymed: tymedGDI, value: clone}
			return oleOK
		}
	}
	return dvFormatEtc
}

// makeGlobalMedium hands a moveable HGLOBAL copy of data to the drop target.
// On failure the caller's HRESULT answers; the medium stays untouched.
func makeGlobalMedium(data []byte, medium *stgMedium) uintptr {
	handle, _, _ := globalAllocProc.Call(gmemMoveable, uintptr(len(data)))
	if handle == 0 {
		return oleOutOfMemory
	}
	pointer, _, _ := globalLockProc.Call(handle)
	if pointer == 0 {
		globalFreeProc.Call(handle)
		return oleOutOfMemory
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(pointer)), len(data)), data)
	globalUnlockProc.Call(handle)
	*medium = stgMedium{tymed: tymedHGlobal, value: handle}
	return oleOK
}

func dataObjectGetDataHere(this uintptr, format *formatEtc, medium *stgMedium) uintptr {
	_ = this
	return oleNotImpl
}

func dataObjectQueryGetData(this uintptr, format *formatEtc) uintptr {
	object := (*dataObject)(unsafe.Pointer(comThis(this)))
	if format == nil || object == nil || object.owner == nil {
		return olePointer
	}
	if format.lindex != -1 {
		return dvFormatEtc
	}
	if format.tymed&tymedHGlobal != 0 {
		if _, ok := object.owner.payloads[format.cfFormat]; ok {
			return oleOK
		}
		if _, ok := object.owner.extraBytes[format.cfFormat]; ok {
			return oleOK
		}
	}
	if format.tymed&tymedIStream != 0 {
		if object.owner.extraStreams[format.cfFormat] != 0 {
			return oleOK
		}
	}
	if format.tymed&tymedGDI != 0 {
		if object.owner.extraBitmaps[format.cfFormat] != 0 {
			return oleOK
		}
	}
	return dvFormatEtc
}

func dataObjectCanonical(this uintptr, format *formatEtc, canonical *formatEtc) uintptr {
	_ = this
	_ = format
	_ = canonical
	return sameFormatEtc
}

func dataObjectSetData(this uintptr, format *formatEtc, medium *stgMedium, releaseFlag uintptr) uintptr {
	object := (*dataObject)(unsafe.Pointer(comThis(this)))
	if format == nil || medium == nil || object == nil || object.owner == nil {
		return olePointer
	}
	if format.lindex != -1 || medium.value == 0 || format.tymed&medium.tymed == 0 {
		return oleInputArgs
	}
	if medium.tymed == tymedIStream {
		state := object.owner
		comCall(medium.value, 1, 0, 0)
		if previous := state.extraStreams[format.cfFormat]; previous != 0 {
			comReleaseInterface(previous)
		}
		state.extraStreams[format.cfFormat] = medium.value
		state.extraFormats[format.cfFormat] = &formatEtc{cfFormat: format.cfFormat, aspect: format.aspect, lindex: format.lindex, tymed: tymedIStream}
		if releaseFlag != 0 {
			releaseStgMedium.Call(uintptr(unsafe.Pointer(medium)))
		}
		return oleOK
	}
	if medium.tymed == tymedGDI {
		clone, _, copyErr := copyImageProc.Call(medium.value, 0, 0, 0, 0x2000)
		if clone == 0 {
			slog.Warn("drag helper bitmap copy failed", "err", copyErr)
			return oleOutOfMemory
		}
		state := object.owner
		if previous := state.extraBitmaps[format.cfFormat]; previous != 0 {
			deleteObjectPr.Call(previous)
		}
		state.extraBitmaps[format.cfFormat] = clone
		state.extraFormats[format.cfFormat] = &formatEtc{cfFormat: format.cfFormat, aspect: format.aspect, lindex: format.lindex, tymed: tymedGDI}
		if releaseFlag != 0 {
			releaseStgMedium.Call(uintptr(unsafe.Pointer(medium)))
		}
		return oleOK
	}
	if medium.tymed != tymedHGlobal {
		return oleInputArgs
	}
	size, _, _ := globalSizeProc.Call(medium.value)
	length := int(size)
	if length <= 0 {
		return dvFormatEtc
	}
	pointer, _, _ := globalLockProc.Call(medium.value)
	if pointer == 0 {
		return oleOutOfMemory
	}
	data := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(pointer)), length)...)
	globalUnlockProc.Call(medium.value)
	if releaseFlag != 0 {
		// fRelease TRUE transfers the entire STGMEDIUM, including an optional
		// pUnkForRelease. ReleaseStgMedium honors both ownership paths.
		releaseStgMedium.Call(uintptr(unsafe.Pointer(medium)))
	}
	state := object.owner
	state.extraBytes[format.cfFormat] = data
	state.extraFormats[format.cfFormat] = &formatEtc{cfFormat: format.cfFormat, aspect: format.aspect, lindex: format.lindex, tymed: tymedHGlobal}
	return oleOK
}

func dataObjectEnumFormatEtc(this uintptr, direction uint32, out *unsafe.Pointer) uintptr {
	object := (*dataObject)(unsafe.Pointer(comThis(this)))
	if out == nil {
		return olePointer
	}
	if object == nil || object.owner == nil || direction != datadirGet {
		*out = nil
		return oleNotImpl
	}
	enumerator := newFormatEnum(object.owner)
	*out = unsafe.Pointer(enumerator)
	return oleOK
}

func dataObjectDAdvise(this uintptr, format *formatEtc, advise uint32, sink, linkage uintptr) uintptr {
	_ = this
	return adviseUnsupported
}
func dataObjectDUnadvise(this uintptr, connection uint32) uintptr {
	_ = this
	return noConnection
}
func dataObjectEnumDAdvise(this uintptr, out *unsafe.Pointer) uintptr {
	_ = this
	_ = out
	return adviseUnsupported
}

func enumNext(this uintptr, count uint32, buffer *formatEtc, fetched *uint32) uintptr {
	enumerator := (*formatEnum)(unsafe.Pointer(comThis(this)))
	if enumerator == nil || enumerator.owner == nil || (buffer == nil && count > 0) || len(enumerator.formats) == 0 {
		return olePointer
	}
	if count == 0 {
		if fetched != nil {
			*fetched = 0
		}
		return oleOK
	}
	remaining := len(enumerator.formats) - enumerator.index
	take := remaining
	if int(count) < take {
		take = int(count)
	}
	if take > 0 {
		target := unsafe.Slice(buffer, take)
		for i := 0; i < take; i++ {
			target[i] = *enumerator.formats[enumerator.index+i]
		}
	}
	enumerator.index += take
	if fetched != nil {
		*fetched = uint32(take)
	}
	if take == int(count) {
		return oleOK
	}
	return oleFalse
}

func enumSkip(this uintptr, count uint32) uintptr {
	enumerator := (*formatEnum)(unsafe.Pointer(comThis(this)))
	if enumerator == nil || enumerator.owner == nil {
		return olePointer
	}
	if remaining := len(enumerator.formats) - enumerator.index; int(count) > remaining {
		enumerator.index = len(enumerator.formats)
		return oleFalse
	}
	enumerator.index += int(count)
	return oleOK
}

func enumReset(this uintptr) uintptr {
	enumerator := (*formatEnum)(unsafe.Pointer(comThis(this)))
	if enumerator == nil || enumerator.owner == nil {
		return olePointer
	}
	enumerator.index = 0
	return oleOK
}

func enumClone(this uintptr, out *unsafe.Pointer) uintptr {
	enumerator := (*formatEnum)(unsafe.Pointer(comThis(this)))
	if out == nil {
		return olePointer
	}
	if enumerator == nil || enumerator.owner == nil {
		*out = nil
		return oleNotImpl
	}
	clone := newFormatEnum(enumerator.owner)
	clone.index = enumerator.index
	*out = unsafe.Pointer(clone)
	return oleOK
}

// newFormatEnum snapshots the state's current format set into a standalone
// enumerator. The snapshot stays stable even if the shell helper adds formats
// to the data object afterwards, and OLE releases the clone on its own when a
// target walks the enum; both are pinned until the next drag retires the set.
func newFormatEnum(state *dragState) *formatEnum {
	formats := make([]*formatEtc, 0, len(state.baseFormats)+len(state.extraFormats))
	formats = append(formats, state.baseFormats...)
	extra := make([]*formatEtc, 0, len(state.extraFormats))
	for id, entry := range state.extraFormats {
		base := slices.ContainsFunc(state.baseFormats, func(candidate *formatEtc) bool { return candidate.cfFormat == id })
		if !base {
			extra = append(extra, entry)
		}
	}
	slices.SortFunc(extra, func(a, b *formatEtc) int { return int(a.cfFormat) - int(b.cfFormat) })
	formats = append(formats, extra...)
	enumerator := &formatEnum{owner: state, formats: formats}
	enumerator.vt = uintptr(unsafe.Pointer(&enumVT[0]))
	atomic.AddUint32(&enumerator.refs, 1)
	state.clones = append(state.clones, enumerator)
	return enumerator
}

// cancelDragsForTest makes the drop source cancel on its first poll, so a test
// can run a real DoDragDrop without dropping anything on the window under the
// user's cursor.
var cancelDragsForTest atomic.Bool

// The press that starts a card drag lands in WebView2's browser process, so
// this thread's key state (the keyState OLE passes in) never sees the button
// go down and OLE would drop immediately. The physical button state is the
// truth for a drag the host took over from the webview.
var getAsyncKeyState = user32.NewProc("GetAsyncKeyState")

func physicalButtonDown() bool {
	for _, vk := range []uintptr{0x01, 0x02} { // VK_LBUTTON, VK_RBUTTON (physical, so swap-safe)
		if state, _, _ := getAsyncKeyState.Call(vk); state&0x8000 != 0 {
			return true
		}
	}
	return false
}

func sourceQueryContinue(this uintptr, escapeFlag uintptr, keyState uintptr) uintptr {
	if escapeFlag != 0 || cancelDragsForTest.Load() {
		return dropCancel
	}
	if keyState&uintptr(mkLeftButton|mkRightButton) == 0 && !physicalButtonDown() {
		if source := (*dropSource)(unsafe.Pointer(this)); atomic.LoadUint32(&source.lastEffect)&effectCopy != 0 {
			return dropDrop
		}
		return dropCancel
	}
	return oleOK
}

func sourceGiveFeedback(this uintptr, effect uintptr) uintptr {
	source := (*dropSource)(unsafe.Pointer(this))
	atomic.StoreUint32(&source.lastEffect, uint32(effect))
	return dropDefault
}

func previousDropFile() string {
	dragMutex.Lock()
	defer dragMutex.Unlock()
	return lastDropPath
}

func recordDropFile(path string) {
	dragMutex.Lock()
	lastDropPath = path
	dragMutex.Unlock()
}

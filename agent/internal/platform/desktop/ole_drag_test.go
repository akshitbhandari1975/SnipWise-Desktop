//go:build windows

package desktop

// In-process verification of the drag source's COM surface. Nothing here
// performs a drag: the tests drive the hand-written IDataObject /
// IEnumFORMATETC through their real vtables (OLE's calling convention) to
// prove the ABI, the format snapshot and the SetData exchange, and exercise
// the shell drag-image helper exactly like DoDragDrop does before the loop
// opens. They must run on a goroutine locked to its OS thread because
// OleInitialize is per-thread; they never touch the session clipboard.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/snipwise/agent/internal/platform"
)

func callSlot(t *testing.T, object uintptr, slot int, args ...uintptr) uintptr {
	t.Helper()
	vtable := vtableOf(object)
	if uint(slot) >= uint(len(vtable)) {
		t.Fatalf("vtable slot %d missing", slot)
	}
	result, _, _ := syscall.SyscallN(vtable[slot], append([]uintptr{object}, args...)...) //nolint:errcheck // the HRESULT return value is what the test inspects; the syscall error channel is unused for COM calls
	return result
}

func expectHR(t *testing.T, name string, hr uintptr) {
	if hr != oleOK {
		t.Fatalf("%s: hr=0x%08x", name, uint32(hr))
	}
}

func pngBytesOf(t *testing.T, width, height int) []byte {
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			picture.Set(x, y, color.NRGBA{R: uint8(x * 29), G: uint8(y * 31), B: 7, A: uint8(200 - (x+y)%56)})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, picture); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buffer.Bytes()
}

func withOLE(t *testing.T, run func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	buildVtables()
	if err := initOLEThread(); err != nil {
		t.Fatalf("OleInitialize: %v", err)
	}
	defer oleUninitializeProc.Call()
	run()
}

func TestDragObjectAbiTextPayload(t *testing.T) {
	withOLE(t, func() {
		state, err := prepareDrag(platformPayloadText("hello drag"))
		if err != nil {
			t.Fatalf("prepareDrag: %v", err)
		}
		if !state.ghostReady {
			t.Fatal("shell drag image helper rejected the text preview")
		}
		object := uintptr(unsafe.Pointer(state.dataObject))

		var asUnknown, asObject unsafe.Pointer
		expectHR(t, "QueryInterface IID_IDataObject", callSlot(t, object, 0,
			uintptr(unsafe.Pointer(&iidDataObject)), uintptr(unsafe.Pointer(&asObject))))
		if uintptr(asObject) != object {
			t.Fatal("QueryInterface returned a different pointer than the object")
		}
		expectHR(t, "QueryInterface IID_IUnknown", callSlot(t, object, 0,
			uintptr(unsafe.Pointer(&iidUnknown)), uintptr(unsafe.Pointer(&asUnknown))))
		// Unknown releases: the caller releases whatever QI returned.
		callSlot(t, object, 2)
		callSlot(t, object, 2)

		var unknown uintptr
		expectHR(t, "EnumFormatEtc", callSlot(t, object, 8, datadirGet, uintptr(unsafe.Pointer(&unknown))))
		if unknown == 0 {
			t.Fatal("EnumFormatEtc returned a null enumerator")
		}
		defer callSlot(t, unknown, 2)

		var enumInterface unsafe.Pointer
		expectHR(t, "enum QueryInterface", callSlot(t, unknown, 0,
			uintptr(unsafe.Pointer(&iidEnumFormats)), uintptr(unsafe.Pointer(&enumInterface))))
		enumerator := uintptr(enumInterface)

		const wanted = 1
		var fetched uint32
		var formats [wanted]formatEtc
		expectHR(t, "enum Next", callSlot(t, enumerator, 3,
			wanted, uintptr(unsafe.Pointer(&formats[0])), uintptr(unsafe.Pointer(&fetched))))
		if fetched != wanted || formats[0].cfFormat != cfUnicode {
			t.Fatalf("enum Next: fetched=%d cfFormat=%d", fetched, formats[0].cfFormat)
		}
		expectHR(t, "enum Reset", callSlot(t, enumerator, 5))
		expectHR(t, "enum Skip to end", callSlot(t, enumerator, 4,
			uintptr(len(state.baseFormats)+len(state.extraFormats))))
		if hr := callSlot(t, enumerator, 4, 1); uint32(hr) != oleFalse {
			t.Fatalf("enum Skip beyond end: hr=0x%x", uint32(hr))
		}

		var wanted2 [1]formatEtc
		wanted2[0].cfFormat = cfUnicode
		wanted2[0].aspect = aspectContent
		wanted2[0].lindex = -1
		wanted2[0].tymed = tymedHGlobal
		var medium stgMedium
		expectHR(t, "GetData CF_UNICODETEXT", callSlot(t, object, 3,
			uintptr(unsafe.Pointer(&wanted2[0])), uintptr(unsafe.Pointer(&medium))))
		if medium.value == 0 || medium.tymed != tymedHGlobal {
			t.Fatalf("GetData medium: tymed=%d value=0x%x", medium.tymed, medium.value)
		}
		size, _, _ := globalSizeProc.Call(medium.value)
		locked, _, _ := globalLockProc.Call(medium.value)
		if locked == 0 {
			t.Fatal("GlobalLock failed on returned medium")
		}
		got := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(locked)), int(size))...)
		globalUnlockProc.Call(medium.value)
		globalFreeProc.Call(medium.value)
		want := utf16Bytes("hello drag")
		if len(got) != len(want) {
			t.Fatalf("Get text length: got %d want %d", len(got), len(want))
		}
		for len(want) > 0 {
			if binary.LittleEndian.Uint16(got) != binary.LittleEndian.Uint16(want) {
				t.Fatal("text payload mismatch")
			}
			got = got[2:]
			want = want[2:]
		}
	})
}

func TestDragObjectSetDataExchange(t *testing.T) {
	withOLE(t, func() {
		state, err := prepareDrag(platformPayloadText("seed"))
		if err != nil {
			t.Fatalf("prepareDrag: %v", err)
		}
		object := uintptr(unsafe.Pointer(state.dataObject))
		testID := formatID("SnipWise Test Format")
		if testID == 0 {
			t.Fatal("RegisterClipboardFormat failed for the test format")
		}

		offer := "carried along"
		handle, _, _ := globalAllocProc.Call(gmemMoveable, uintptr(len(offer)+1))
		if handle == 0 {
			t.Fatal("GlobalAlloc failed")
		}
		locked, _, _ := globalLockProc.Call(handle)
		copy(unsafe.Slice((*byte)(unsafe.Pointer(locked)), len(offer)+1), "carried along\x00")
		globalUnlockProc.Call(handle)

		format := formatEtc{cfFormat: testID, aspect: aspectContent, lindex: -1, tymed: tymedHGlobal}
		medium := stgMedium{tymed: tymedHGlobal, value: handle}
		expectHR(t, "SetData", callSlot(t, object, 7,
			uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&medium)), 1))
		// SetData took ownership of medium and released it after copying.

		if _, ok := state.extraBytes[testID]; !ok {
			t.Fatal("SetData did not record the extra payload")
		}
		var query formatEtc
		query.cfFormat = testID
		query.aspect = aspectContent
		query.lindex = -1
		query.tymed = tymedHGlobal
		expectHR(t, "QueryGetData after SetData", callSlot(t, object, 5, uintptr(unsafe.Pointer(&query))))

		var fresh uintptr
		expectHR(t, "EnumFormatEtc after SetData", callSlot(t, object, 8, datadirGet, uintptr(unsafe.Pointer(&fresh))))
		found := false
		for range len(state.baseFormats) + len(state.extraFormats) {
			var fetched uint32
			var next [1]formatEtc
			_ = callSlot(t, fresh, 3, 1, uintptr(unsafe.Pointer(&next[0])), uintptr(unsafe.Pointer(&fetched)))
			if fetched == 0 {
				break
			}
			if next[0].cfFormat == testID {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("fresh enum missed the SetData format")
		}
		callSlot(t, fresh, 2)

		var roundtrip stgMedium
		expectHR(t, "GetData of SetData payload", callSlot(t, object, 3,
			uintptr(unsafe.Pointer(&query)), uintptr(unsafe.Pointer(&roundtrip))))
		size, _, _ := globalSizeProc.Call(roundtrip.value)
		payloadLocked, _, _ := globalLockProc.Call(roundtrip.value)
		got := string(unsafe.Slice((*byte)(unsafe.Pointer(payloadLocked)), int(size)))
		globalUnlockProc.Call(roundtrip.value)
		globalFreeProc.Call(roundtrip.value)
		if strings.TrimRight(got, "\x00") != offer {
			t.Fatalf("SetData round trip: got %q", got)
		}
	})
}

func TestDragObjectAbiImagePayload(t *testing.T) {
	withOLE(t, func() {
		if size := unsafe.Sizeof(formatEtc{}); size != 32 {
			t.Fatalf("FORMATETC x64 ABI size: got %d, want 32", size)
		}
		if unsafe.Offsetof(formatEtc{}.device) != 8 || unsafe.Offsetof(formatEtc{}.aspect) != 16 || unsafe.Offsetof(formatEtc{}.tymed) != 24 {
			t.Fatal("FORMATETC fields do not match the Windows x64 ABI")
		}
		if size := unsafe.Sizeof(shDragImage{}); size != 32 {
			t.Fatalf("SHDRAGIMAGE x64 ABI size: got %d, want 32", size)
		}
		if effectCopy != 1 {
			t.Fatalf("OLE copy effect must be DROPEFFECT_COPY (1), got %d", effectCopy)
		}
		asset := pngBytesOf(t, 9, 9)
		state, err := prepareDrag(platform.DragPayload{Kind: platform.DragImage, PNG: asset})
		if err != nil {
			t.Fatalf("prepareDrag: %v", err)
		}
		if !state.ghostReady {
			t.Fatal("shell drag-image helper rejected the image preview")
		}
		if len(state.extraStreams) == 0 {
			t.Fatal("shell drag-image helper did not provide its stream format")
		}
		for id := range state.extraStreams {
			format := formatEtc{cfFormat: id, aspect: aspectContent, lindex: -1, tymed: tymedIStream}
			var stream stgMedium
			expectHR(t, "GetData shell stream", callSlot(t, uintptr(unsafe.Pointer(state.dataObject)), 3,
				uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&stream))))
			if stream.tymed != tymedIStream || stream.value == 0 {
				t.Fatalf("shell stream medium: tymed=%d value=0x%x", stream.tymed, stream.value)
			}
			releaseStgMedium.Call(uintptr(unsafe.Pointer(&stream)))
			break
		}
		object := uintptr(unsafe.Pointer(state.dataObject))
		if state.dropFile == "" {
			t.Fatal("image drag wrote no temp drop file")
		}
		if onDisk, readErr := os.ReadFile(state.dropFile); readErr != nil || !bytes.Equal(onDisk, asset) {
			t.Fatalf("temp drop file is not the asset: %v", readErr)
		}
		defer os.Remove(state.dropFile)

		var fresh uintptr
		expectHR(t, "EnumFormatEtc", callSlot(t, object, 8, datadirGet, uintptr(unsafe.Pointer(&fresh))))
		defer callSlot(t, fresh, 2)
		var seen [8]formatEtc
		expected := map[uint16]bool{cfHDrop: true, cfDib: true, cfDibV5: true, formatID("PNG"): true, formatID("Preferred DropEffect"): true}
		// Drain one slot at a time: when fewer formats remain than were
		// asked for the enum answers S_FALSE with the remainder, which is
		// correct behavior this test must accept rather than demand S_OK.
		for index := 0; index < len(seen); index++ {
			var fetched uint32
			hr := uint32(callSlot(t, fresh, 3, 1, uintptr(unsafe.Pointer(&seen[index])), uintptr(unsafe.Pointer(&fetched))))
			if fetched == 0 {
				break
			}
			if seen[index].cfFormat == 0 {
				continue
			}
			if index == 0 && seen[index].cfFormat != formatID("PNG") {
				t.Fatalf("image format priority: got %d, want PNG first", seen[index].cfFormat)
			}
			if !expected[seen[index].cfFormat] && state.extraFormats[seen[index].cfFormat] == nil {
				t.Fatalf("unexpected format in image enum: %d", seen[index].cfFormat)
			}
			delete(expected, seen[index].cfFormat)
			if hr == oleFalse {
				break
			}
		}
		if len(expected) != 0 {
			t.Fatalf("image enum missed formats: %v", expected)
		}

		// The DIB payload must be a BITMAPINFOHEADER sized block with the
		// classic negative-height top-down orientation and 32bpp.
		dibQuery := formatEtc{cfFormat: cfDib, aspect: aspectContent, lindex: -1, tymed: tymedHGlobal}
		var dibMedium stgMedium
		expectHR(t, "GetData CF_DIB", callSlot(t, object, 3,
			uintptr(unsafe.Pointer(&dibQuery)), uintptr(unsafe.Pointer(&dibMedium))))
		size, _, _ := globalSizeProc.Call(dibMedium.value)
		locked, _, _ := globalLockProc.Call(dibMedium.value)
		header := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(locked)), int(size))...)
		globalUnlockProc.Call(dibMedium.value)
		globalFreeProc.Call(dibMedium.value)
		if len(header) < 40 {
			t.Fatalf("CF_DIB block too short: %d", len(header))
		}
		if infoSize := binary.LittleEndian.Uint32(header[0:]); infoSize != 40 {
			t.Fatalf("BITMAPINFOHEADER biSize: %d", infoSize)
		}
		if width := binary.LittleEndian.Uint32(header[4:]); width != 9 {
			t.Fatalf("CF_DIB width: %d", width)
		}
		if height := binary.LittleEndian.Uint32(header[8:]); int32(height) != -9 {
			t.Fatalf("CF_DIB height: %d", height)
		}
		if got := header[40:44]; !bytes.Equal(got, []byte{7, 0, 0, 200}) {
			t.Fatalf("CF_DIB first pixel must be BGRA: got %v", got)
		}

		// A target may ask for any supported medium, not only HGLOBAL.
		compositeQuery := formatEtc{cfFormat: cfDibV5, aspect: aspectContent, lindex: -1, tymed: tymedHGlobal | 4}
		expectHR(t, "QueryGetData CF_DIBV5 with medium mask", callSlot(t, object, 5,
			uintptr(unsafe.Pointer(&compositeQuery))))
		var v5Medium stgMedium
		expectHR(t, "GetData CF_DIBV5 with medium mask", callSlot(t, object, 3,
			uintptr(unsafe.Pointer(&compositeQuery)), uintptr(unsafe.Pointer(&v5Medium))))
		v5Size, _, _ := globalSizeProc.Call(v5Medium.value)
		v5Locked, _, _ := globalLockProc.Call(v5Medium.value)
		v5 := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(v5Locked)), int(v5Size))...)
		globalUnlockProc.Call(v5Medium.value)
		globalFreeProc.Call(v5Medium.value)
		if len(v5) != 124+9*9*4 || binary.LittleEndian.Uint32(v5) != 124 {
			t.Fatalf("CF_DIBV5 size/header: got %d bytes", len(v5))
		}
		if binary.LittleEndian.Uint32(v5[16:]) != 3 || binary.LittleEndian.Uint32(v5[52:]) != 0xff000000 {
			t.Fatal("CF_DIBV5 lost its bitfields or alpha mask")
		}
		if got := v5[124:128]; !bytes.Equal(got, []byte{7, 0, 0, 200}) {
			t.Fatalf("CF_DIBV5 first pixel must be BGRA: got %v", got)
		}

		// A release only drops after a target has accepted the copy. An
		// unaccepted release must cancel instead of opening the clip below.
		source := uintptr(unsafe.Pointer(state.source))
		expectHR(t, "source QI", callSlot(t, source, 0,
			uintptr(unsafe.Pointer(&iidDropSource)), uintptr(unsafe.Pointer(new(unsafe.Pointer)))))
		if hr := callSlot(t, source, 3, 0, uintptr(mkLeftButton)); uint32(hr) != oleOK {
			t.Fatalf("QueryContinueDrag(LBUTTON held): hr=0x%x", uint32(hr))
		}
		if hr := callSlot(t, source, 3, 0, 0); uint32(hr) != dropCancel {
			t.Fatal("QueryContinueDrag(released without target) did not cancel")
		}
		if hr := callSlot(t, source, 4, effectCopy); uint32(hr) != dropDefault {
			t.Fatal("GiveFeedback(copy) did not retain the default cursor")
		}
		if hr := callSlot(t, source, 3, 0, 0); uint32(hr) != dropDrop {
			t.Fatal("QueryContinueDrag(released over target) did not request the drop")
		}
		if hr := callSlot(t, source, 4, 0); uint32(hr) != dropDefault {
			t.Fatal("GiveFeedback(no target) did not retain the default cursor")
		}
		if hr := callSlot(t, source, 3, 0, 0); uint32(hr) != dropCancel {
			t.Fatal("QueryContinueDrag(released after leaving target) did not cancel")
		}
	})
}

func platformPayloadText(text string) platform.DragPayload {
	return platform.DragPayload{Kind: platform.DragText, Text: text}
}

// TestDoDragDropAcceptsDataObject runs the real OLE drag loop. OLE queries the
// data object for IID_IDataObject before the loop starts; a wrong IID made
// every field drag fail with E_NOINTERFACE (0x80004002) before this test
// existed. The source cancels on its first poll, so nothing is dropped.
func TestDoDragDropAcceptsDataObject(t *testing.T) {
	cancelDragsForTest.Store(true)
	defer cancelDragsForTest.Store(false)
	done := make(chan error, 1)
	threadID := make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		id, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId").Call()
		threadID <- id
		done <- runSnipDrag(platform.DragPayload{Kind: platform.DragText, Text: "snipwise drag test"})
	}()
	// The drag loop polls the source only when input arrives; a posted mouse
	// move wakes it without moving the user's real cursor.
	id := <-threadID
	postThread := user32.NewProc("PostThreadMessageW")
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("DoDragDrop rejected our data object: %v", err)
			}
			return
		case <-time.After(50 * time.Millisecond):
			postThread.Call(id, wmMouseMove, 0, 0)
		}
	}
}

func TestChromiumCustomDataPickle(t *testing.T) {
	got := chromiumCustomData(map[string]string{"ab": "c"})
	want := []byte{
		20, 0, 0, 0, // pickle payload size
		1, 0, 0, 0, // pair count
		2, 0, 0, 0, 'a', 0, 'b', 0, // "ab"
		1, 0, 0, 0, 'c', 0, 0, 0, // "c" padded to 4 bytes
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("pickle = %v, want %v", got, want)
	}
}

func TestHDropListIsDoubleNullTerminated(t *testing.T) {
	data := hdropBytes(`C:\tmp\a.png`)
	if len(data) < 24 || data[len(data)-1] != 0 || data[len(data)-2] != 0 || data[len(data)-3] != 0 || data[len(data)-4] != 0 {
		t.Fatalf("CF_HDROP must end with two UTF-16 nulls, got tail %v", data[len(data)-6:])
	}
	if got, want := len(data), 20+2*len(`C:\tmp\a.png`)+4; got != want {
		t.Fatalf("CF_HDROP length = %d, want %d", got, want)
	}
}

func TestDragResultCodesMatchWinError(t *testing.T) {
	// winerror.h: DRAGDROP_S_DROP, _CANCEL, _USEDEFAULTCURSORS.
	if dropDrop != 0x00040100 || dropCancel != 0x00040101 || dropDefault != 0x00040102 {
		t.Fatalf("drag result codes are wrong: drop=%#x cancel=%#x default=%#x", dropDrop, dropCancel, dropDefault)
	}
}

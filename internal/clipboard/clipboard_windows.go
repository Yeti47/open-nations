package clipboard

import (
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	getClipboardData = user32.NewProc("GetClipboardData")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
)

const cfUnicodeText = 13

// Read returns the clipboard's text.
func Read() (string, error) {
	// The clipboard is opened for the calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Another program may hold it open for a moment.
	var err error
	opened := false
	for range 10 {
		var r uintptr
		if r, _, err = openClipboard.Call(0); r != 0 {
			opened = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !opened {
		return "", fmt.Errorf("clipboard: OpenClipboard: %w", err)
	}
	defer closeClipboard.Call()
	h, _, err := getClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", fmt.Errorf("clipboard: no text: %w", err)
	}
	p, _, err := globalLock.Call(h)
	if p == 0 {
		return "", fmt.Errorf("clipboard: GlobalLock: %w", err)
	}
	defer globalUnlock.Call(h)
	// p points into the clipboard's global memory, not the Go heap.
	return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p))), nil
}

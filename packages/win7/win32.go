//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsTabStop          = 0x00010000
	wsVScroll          = 0x00200000
	wsExAppWindow      = 0x00040000
	wsExClientEdge     = 0x00000200
	wsExComposited     = 0x02000000

	esMultiline   = 0x00000004
	esAutoVScroll = 0x00000040
	esWantReturn  = 0x00001000
	esNoHideSel   = 0x00000100
	esPassword    = 0x00000020

	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmActivate      = 0x0006
	wmSetFocus      = 0x0007
	wmKillFocus     = 0x0008
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmSetCursor     = 0x0020
	wmGetMinMaxInfo = 0x0024
	wmSetFont       = 0x0030
	wmGetTextLength = 0x000E
	wmSetText       = 0x000C
	wmGetText       = 0x000D
	wmKeyDown       = 0x0100
	wmKeyUp         = 0x0101
	wmChar          = 0x0102
	wmCommand       = 0x0111
	wmTimer         = 0x0113
	wmCtlColorEdit  = 0x0133
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmMouseWheel    = 0x020A
	wmMouseLeave    = 0x02A3
	wmUser          = 0x0400

	vkReturn  = 0x0D
	vkEscape  = 0x1B
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12
	vkTab     = 0x09
	vkBack    = 0x08
	vkUp      = 0x26
	vkDown    = 0x28

	swShowMaximized = 3
	swShowNormal    = 1
	swShow          = 5

	colorEditText  = 0x00000000
	transparent    = 1
	idiApplication = 32512
	idcArrow       = 32512
	idcIBeam       = 32513
	idcSizeWE      = 32644
	idcHand        = 32649

	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	mbIconWarning     = 0x00000030
	mbIconInformation = 0x00000040
	idYes             = 6
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

type rect struct {
	left, top, right, bottom int32
}

type point struct {
	x, y int32
}

type minMaxInfo struct {
	reserved     point
	maxSize      point
	maxPosition  point
	minTrackSize point
	maxTrackSize point
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

func rgb(r, g, b uint32) uintptr {
	return uintptr(r | g<<8 | b<<16)
}

func getModuleHandle() uintptr {
	h, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	return h
}

func loadCursor(id uintptr) uintptr {
	h, _, _ := user32.NewProc("LoadCursorW").Call(0, id)
	return h
}

func loadIcon(id uintptr) uintptr {
	h, _, _ := user32.NewProc("LoadIconW").Call(0, id)
	return h
}

// appIcon returns the icon embedded through win7.rc, falling back to the
// stock application icon when the binary was built without resources.
func appIcon() uintptr {
	if h, _, _ := user32.NewProc("LoadIconW").Call(getModuleHandle(), 1); h != 0 {
		return h
	}
	return loadIcon(idiApplication)
}

func registerClass(name string, proc uintptr, cursor uintptr) uint16 {
	clsName, _ := syscall.UTF16PtrFromString(name)
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		style:         0x0003, // CS_HREDRAW | CS_VREDRAW
		lpfnWndProc:   proc,
		hInstance:     getModuleHandle(),
		hIcon:         appIcon(),
		hCursor:       cursor,
		hbrBackground: 0,
		lpszClassName: clsName,
	}
	atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	return uint16(atom)
}

func createWindow(className, title string, style uintptr, exStyle uintptr, parent uintptr, x, y, w, h int32, id uintptr) uintptr {
	cn, _ := syscall.UTF16PtrFromString(className)
	tn, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, _ := user32.NewProc("CreateWindowExW").Call(
		exStyle, uintptr(unsafe.Pointer(cn)), uintptr(unsafe.Pointer(tn)), style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, id, getModuleHandle(), 0,
	)
	return hwnd
}

func showWindow(hwnd uintptr, cmd int) {
	user32.NewProc("ShowWindow").Call(hwnd, uintptr(cmd))
}

func updateWindow(hwnd uintptr) {
	user32.NewProc("UpdateWindow").Call(hwnd)
}

func invalidate(hwnd uintptr) {
	user32.NewProc("InvalidateRect").Call(hwnd, 0, 0)
}

func destroyWindow(hwnd uintptr) {
	user32.NewProc("DestroyWindow").Call(hwnd)
}

func postMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr) {
	user32.NewProc("PostMessageW").Call(hwnd, uintptr(msg), wparam, lparam)
}

func sendMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := user32.NewProc("SendMessageW").Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func setWindowText(hwnd uintptr, s string) {
	p, _ := syscall.UTF16PtrFromString(s)
	user32.NewProc("SetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(p)))
}

func getWindowText(hwnd uintptr) string {
	n, _, _ := user32.NewProc("GetWindowTextLengthW").Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+2)
	user32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func moveWindow(hwnd uintptr, x, y, w, h int32) {
	user32.NewProc("MoveWindow").Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

func setFocus(hwnd uintptr) {
	user32.NewProc("SetFocus").Call(hwnd)
}

func getClientRect(hwnd uintptr) (int, int) {
	var r rect
	user32.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return int(r.right - r.left), int(r.bottom - r.top)
}

func enableWindow(hwnd uintptr, enable bool) {
	v := uintptr(0)
	if enable {
		v = 1
	}
	user32.NewProc("EnableWindow").Call(hwnd, v)
}

func setForeground(hwnd uintptr) {
	user32.NewProc("SetForegroundWindow").Call(hwnd)
}

func setTimer(hwnd uintptr, id uintptr, ms uint32) {
	user32.NewProc("SetTimer").Call(hwnd, id, uintptr(ms), 0)
}

func killTimer(hwnd, id uintptr) {
	user32.NewProc("KillTimer").Call(hwnd, id)
}

func getKeyState(vk int) uint16 {
	r, _, _ := user32.NewProc("GetKeyState").Call(uintptr(vk))
	return uint16(r)
}

func getCursorPos() (int, int) {
	var p point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	return int(p.x), int(p.y)
}

func clientToScreen(hwnd uintptr, x, y int32) (int, int) {
	p := point{x, y}
	user32.NewProc("ClientToScreen").Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return int(p.x), int(p.y)
}

func screenToClient(hwnd uintptr, x, y int32) (int, int) {
	p := point{x, y}
	user32.NewProc("ScreenToClient").Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return int(p.x), int(p.y)
}

func messageBox(parent uintptr, text, caption string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(caption)
	r, _, _ := user32.NewProc("MessageBoxW").Call(parent, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return int(r)
}

func makeIntResource(id uintptr) uintptr { return id }

func setProcessDPIAware() {
	user32.NewProc("SetProcessDPIAware").Call()
}

// GetAsyncKeyState reports key state without touching the thread's message
// queue. A modal shell dialog (folder picker) runs its own loop, so the panel's
// hover caches need refreshing after it closes.
func getAsyncKeyState(vk int) uint16 {
	r, _, _ := user32.NewProc("GetAsyncKeyState").Call(uintptr(vk))
	return uint16(r)
}

// lowLevelMouse extracts signed client coordinates from an LPARAM.
func lowLevelMouse(lparam uintptr) (int, int) {
	x := int(int16(lparam & 0xffff))
	y := int(int16((lparam >> 16) & 0xffff))
	return x, y
}

var (
	procSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	procGetWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	procCallWindowProc   = user32.NewProc("CallWindowProcW")
)

func setWindowLongPtr(hwnd uintptr, index int, value uintptr) uintptr {
	r, _, _ := procSetWindowLongPtr.Call(hwnd, uintptr(index), value)
	return r
}

func getWindowLongPtr(hwnd uintptr, index int) uintptr {
	r, _, _ := procGetWindowLongPtr.Call(hwnd, uintptr(index))
	return r
}

func callWindowProc(proc, hwnd, msg, wparam, lparam uintptr) uintptr {
	r, _, _ := procCallWindowProc.Call(proc, hwnd, msg, wparam, lparam)
	return r
}

// setClipboard copies s to the Windows clipboard as CF_UNICODETEXT.
func setClipboard(s string) bool {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return false
	}
	if r, _, _ := user32.NewProc("OpenClipboard").Call(0); r == 0 {
		return false
	}
	defer user32.NewProc("CloseClipboard").Call()
	user32.NewProc("EmptyClipboard").Call()
	h, _, _ := kernel32.NewProc("GlobalAlloc").Call(0x0002, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	ptr, _, _ := kernel32.NewProc("GlobalLock").Call(h)
	if ptr == 0 {
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u))
	copy(dst, u)
	kernel32.NewProc("GlobalUnlock").Call(h)
	if r, _, _ := user32.NewProc("SetClipboardData").Call(0x000D, h); r == 0 {
		return false
	}
	return true
}

//go:build windows

package main

/*
#cgo CFLAGS: -I.
#cgo LDFLAGS: -lgdiplus -lgdi32 -luser32 -lole32
#include "gp.h"
#include <stdlib.h>
*/
import "C"

import (
	"image"
	"image/color"
	"sync"
	"syscall"
	"unsafe"
)

// Color helpers use 0xAARRGGBB, matching GDI+ ARGB values.
const (
	colWhite       uint32 = 0xFFFFFFFF
	colInk         uint32 = 0xFF111827
	colInkSoft     uint32 = 0xFF374151
	colMuted       uint32 = 0xFF6B7280
	colFaint       uint32 = 0xFF9CA3AF
	colLine        uint32 = 0xFFE5E7EB
	colLineSoft    uint32 = 0xFFF0F1F3
	colPanel       uint32 = 0xFFF7F8FA
	colSidebar     uint32 = 0xFF17191D
	colSidebarCard uint32 = 0xFF22252B
	colSidebarText uint32 = 0xFFEDEFF3
	colSidebarMute uint32 = 0xFF8F96A3
	colAccent      uint32 = 0xFF2563EB
	colAccentSoft  uint32 = 0xFFEFF5FF
	colGreen       uint32 = 0xFF16A34A
	colRed         uint32 = 0xFFDC2626
	colAmber       uint32 = 0xFFD97706
	colCodeBg      uint32 = 0xFF0F172A
	colCodeHead    uint32 = 0xFF1E293B
	colCodeText    uint32 = 0xFFE2E8F0
	colCodeMuted   uint32 = 0xFF94A3B8
	colReasonBg    uint32 = 0xFFF6F7F9
)

func argb(r, g, b, a uint8) uint32 {
	return uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

func withAlpha(c uint32, a uint8) uint32 {
	return c&0x00FFFFFF | uint32(a)<<24
}

func mix(c1, c2 uint32, t float32) uint32 {
	if t <= 0 {
		return c1
	}
	if t >= 1 {
		return c2
	}
	r1, g1, b1 := float32((c1>>16)&0xff), float32((c1>>8)&0xff), float32(c1&0xff)
	r2, g2, b2 := float32((c2>>16)&0xff), float32((c2>>8)&0xff), float32(c2&0xff)
	r := uint32(r1 + (r2-r1)*t)
	g := uint32(g1 + (g2-g1)*t)
	b := uint32(b1 + (b2-b1)*t)
	return 0xFF000000 | r<<16 | g<<8 | b
}

var gpOnce sync.Once

func gfxStart() {
	gpOnce.Do(func() {
		C.gp_startup()
	})
}

// Font is a cached GDI+ font. Fonts live for the lifetime of the process.
type Font struct {
	ptr unsafe.Pointer
	px  float32
}

var (
	fontMu    sync.Mutex
	fontCache = map[string]*Font{}
)

func font(name string, px float32, style int) *Font {
	key := name + "|" + itoa(int(px*4)) + "|" + itoa(style)
	fontMu.Lock()
	defer fontMu.Unlock()
	if f, ok := fontCache[key]; ok {
		return f
	}
	nameW, _ := syscall.UTF16PtrFromString(name)
	f := &Font{px: px}
	f.ptr = C.gp_font_create((*C.wchar_t)(unsafe.Pointer(nameW)), C.float(px), C.int(style))
	if f.ptr == nil {
		f.ptr = C.gp_font_create((*C.wchar_t)(unsafe.Pointer(syscall.StringToUTF16Ptr("Segoe UI"))), C.float(px), C.int(style))
	}
	fontCache[key] = f
	return f
}

// Graphics wraps a GDI+ drawing context bound to a memory DC.
type Graphics struct {
	ptr unsafe.Pointer
}

func newGraphics(hdc uintptr, clearType bool) *Graphics {
	gfxStart()
	p := C.gp_gfx_from_hdc(C.HDC(unsafe.Pointer(hdc)))
	if p == nil {
		return nil
	}
	q := C.int(0)
	if clearType {
		q = 1
	}
	C.gp_gfx_set_quality(p, q)
	return &Graphics{ptr: p}
}

func (g *Graphics) free() {
	if g != nil && g.ptr != nil {
		C.gp_gfx_delete(g.ptr)
		g.ptr = nil
	}
}

func (g *Graphics) clear(c uint32)                 { C.gp_gfx_clear(g.ptr, C.uint32_t(c)) }
func (g *Graphics) fillRect(x, y, w, h float32, c uint32) {
	C.gp_fill_rect(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h), C.uint32_t(c))
}
func (g *Graphics) fillRound(x, y, w, h, r float32, c uint32) {
	C.gp_fill_round_rect(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h), C.float(r), C.uint32_t(c))
}
func (g *Graphics) strokeRound(x, y, w, h, r float32, c uint32, sw float32) {
	C.gp_stroke_round_rect(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h), C.float(r), C.uint32_t(c), C.float(sw))
}
func (g *Graphics) strokeRect(x, y, w, h float32, c uint32, sw float32) {
	C.gp_stroke_rect(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h), C.uint32_t(c), C.float(sw))
}
func (g *Graphics) fillEllipse(x, y, w, h float32, c uint32) {
	C.gp_fill_ellipse(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h), C.uint32_t(c))
}
func (g *Graphics) strokeEllipse(x, y, w, h float32, c uint32, sw float32) {
	C.gp_stroke_ellipse(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h), C.uint32_t(c), C.float(sw))
}
func (g *Graphics) line(x1, y1, x2, y2 float32, c uint32, sw float32) {
	C.gp_stroke_line(g.ptr, C.float(x1), C.float(y1), C.float(x2), C.float(y2), C.uint32_t(c), C.float(sw))
}
func (g *Graphics) arc(cx, cy, r, start, sweep float32, c uint32, sw float32) {
	C.gp_stroke_arc(g.ptr, C.float(cx), C.float(cy), C.float(r), C.float(start), C.float(sweep), C.uint32_t(c), C.float(sw))
}
func (g *Graphics) polygon(pts []float32, c uint32) {
	if len(pts) < 6 {
		return
	}
	C.gp_fill_polygon(g.ptr, (*C.float)(unsafe.Pointer(&pts[0])), C.int(len(pts)/2), C.uint32_t(c))
}
func (g *Graphics) save() unsafe.Pointer { return C.gp_clip_save(g.ptr) }
func (g *Graphics) restore(s unsafe.Pointer) {
	C.gp_clip_restore(g.ptr, s)
}
func (g *Graphics) clipRect(x, y, w, h float32) {
	C.gp_clip_rect(g.ptr, C.float(x), C.float(y), C.float(w), C.float(h))
}

func (g *Graphics) measure(f *Font, s string) (w, h float32) {
	if f == nil || f.ptr == nil || s == "" {
		return 0, 0
	}
	u := utf16(s)
	var oh C.float
	var cw C.float
	if len(u) > 1 {
		cw = C.gp_text_measure(g.ptr, f.ptr, (*C.wchar_t)(unsafe.Pointer(&u[0])), C.int(len(u)-1), &oh)
	}
	return float32(cw), float32(oh)
}

func (g *Graphics) text(f *Font, s string, x, y, w, h float32, c uint32, align int, trim bool) {
	if f == nil || f.ptr == nil || s == "" {
		return
	}
	u := utf16(s)
	if len(u) <= 1 {
		return
	}
	t := C.int(0)
	if trim {
		t = 1
	}
	C.gp_text_draw(g.ptr, f.ptr, (*C.wchar_t)(unsafe.Pointer(&u[0])), C.int(len(u)-1), C.float(x), C.float(y), C.float(w), C.float(h), C.uint32_t(c), C.int(align), t)
}

func utf16(s string) []uint16 {
	r := syscall.StringToUTF16(s)
	return r
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// DIB is an off-screen 32-bit top-down bitmap that can be drawn into and read
// back as an image (used for double buffering and for --snapshot).
type DIB struct {
	width, height int
	hdc           uintptr
	hbitmap       uintptr
	old           uintptr
	bits          uintptr
}

func newDIB(width, height int) *DIB {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	screenDC, _, _ := user32.NewProc("GetDC").Call(0)
	memDC, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(screenDC)
	bmp, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(screenDC, uintptr(width), uintptr(height))
	old, _, _ := gdi32.NewProc("SelectObject").Call(memDC, bmp)
	user32.NewProc("ReleaseDC").Call(0, screenDC)
	return &DIB{width: width, height: height, hdc: memDC, hbitmap: bmp, old: old}
}

func (d *DIB) free() {
	if d == nil {
		return
	}
	if d.hdc != 0 {
		gdi32.NewProc("SelectObject").Call(d.hdc, d.old)
		gdi32.NewProc("DeleteDC").Call(d.hdc)
		d.hdc = 0
	}
	if d.hbitmap != 0 {
		gdi32.NewProc("DeleteObject").Call(d.hbitmap)
		d.hbitmap = 0
	}
}

// blit copies the whole DIB onto the given HDC.
func (d *DIB) blit(dst uintptr) {
	gdi32.NewProc("BitBlt").Call(dst, 0, 0, uintptr(d.width), uintptr(d.height), d.hdc, 0, 0, 0x00CC0020)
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

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

// image converts the DIB into an RGBA image. GDI/GDI+ draws into a 32bpp DIB
// as BGRA with a zero alpha byte, so alpha is forced opaque here.
func (d *DIB) image() *image.RGBA {
	buf := make([]byte, d.width*d.height*4)
	bi := bitmapInfo{}
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bitmapInfoHeader{}))
	bi.bmiHeader.biWidth = int32(d.width)
	bi.bmiHeader.biHeight = -int32(d.height)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = 0 // BI_RGB
	gdi32.NewProc("GetDIBits").Call(d.hdc, d.hbitmap, 0, uintptr(d.height), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), 0)
	img := image.NewRGBA(image.Rect(0, 0, d.width, d.height))
	for y := 0; y < d.height; y++ {
		for x := 0; x < d.width; x++ {
			i := (y*d.width + x) * 4
			img.SetRGBA(x, y, color.RGBA{R: buf[i+2], G: buf[i+1], B: buf[i], A: 255})
		}
	}
	return img
}


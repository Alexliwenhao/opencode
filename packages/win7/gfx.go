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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// desktopThemeDef mirrors one entry of packages/desktop/apps/desktop/assets/themes.json
// with its light/dark overlay colours already resolved to 0xAARRGGBB.
type desktopThemeDef struct {
	ID           string
	Name         string
	OverlayLight map[string]uint32
	OverlayDark  map[string]uint32
}

var (
	currentTokens    map[string]uint32
	currentThemeID   = "oc-2"
	currentThemeName = "OpenCode"
	currentDark      bool
)

// dtheme resolves a semantic token name of the active OpenCode desktop theme.
func dtheme(name string) uint32 {
	if c, ok := currentTokens[name]; ok {
		return c
	}
	if c, ok := desktopThemeLight[name]; ok {
		return c
	}
	return 0xFF000000
}

// Color helpers use 0xAARRGGBB, matching GDI+ ARGB values. The semantic colors
// below are resolved from the active OpenCode desktop theme (generated into
// desktop_theme_gen.go from packages/desktop assets) and refreshed whenever the
// user picks another bundled theme or toggles dark mode.
var (
	colWhite uint32 = 0xFFFFFFFF

	colInk         uint32
	colInkSoft     uint32
	colMuted       uint32
	colFaint       uint32
	colLine        uint32
	colLineSoft    uint32
	colPanel       uint32
	colSidebar     uint32
	colSidebarCard uint32
	colSidebarText uint32
	colSidebarMute uint32
	colAccent      uint32
	colAccentSoft  uint32
	colGreen       uint32
	colGreenBg     uint32
	colRed         uint32
	colRedBg       uint32
	colAmber       uint32
	colAmberBg     uint32
	colCodeBg      uint32
	colCodeHead    uint32
	colCodeText    uint32
	colCodeMuted   uint32
	colReasonBg    uint32

	// Rune desktop surface / chrome tokens.
	colBgBase       uint32
	colBgDeep       uint32
	colSurface      uint32
	colLayer1       uint32
	colLayer2       uint32
	colLayer3       uint32
	colHover        uint32
	colContrast     uint32
	colSubmit       uint32
	colSubmitText   uint32
	colFocus        uint32
	colBorderStrong uint32
	colIconMuted    uint32
	colIconFaint    uint32
	colBlueBg       uint32
	colBlueFg       uint32
	colYellowIcon   uint32

	// Syntax highlighting tokens.
	synComment  uint32
	synString   uint32
	synKeyword  uint32
	synProperty uint32
	synType     uint32
	synConstant uint32
	synPunctu   uint32
	synVariable uint32
	synInfo     uint32

	// Derived helpers refreshed with the palette.
	colScrollThumb     uint32
	colScrollThumbDrag uint32
	colSubmitHover     uint32
	colErrorBorder     uint32
	colWarnBorder      uint32
	colWarnText        uint32
)

func init() { applyDesktopTheme("oc-2", false) }

func desktopThemeIndex(id string) int {
	for i := range desktopThemeDefs {
		if desktopThemeDefs[i].ID == id {
			return i
		}
	}
	return 0
}

// applyDesktopTheme activates a bundled themes.json theme (light or dark mode).
// It mirrors upstream's overlay model: theme.json's resolved base tokens with the
// theme's own light/dark overlay laid on top.
func applyDesktopTheme(id string, dark bool) {
	idx := desktopThemeIndex(id)
	def := desktopThemeDefs[idx]
	base := desktopBaseLight
	if dark {
		base = desktopBaseDark
	}
	overlay := def.OverlayLight
	if dark {
		overlay = def.OverlayDark
	}
	tokens := make(map[string]uint32, len(base)+len(overlay)+4)
	for k, v := range base {
		tokens[k] = v
	}
	for k, v := range overlay {
		tokens[k] = v
	}
	currentTokens = tokens
	currentThemeID = def.ID
	currentThemeName = def.Name
	currentDark = dark

	colInk = dtheme("text-strong")
	colInkSoft = dtheme("icon-icon-base")
	colMuted = dtheme("text-text-muted")
	colFaint = dtheme("text-weak")
	colLine = dtheme("border-border-base")
	colLineSoft = dtheme("border-border-muted")
	colPanel = dtheme("background-bg-deep")
	colSidebar = colPanel
	colSidebarCard = dtheme("background-bg-layer-02")
	colSidebarText = colInk
	colSidebarMute = colFaint
	colAccent = dtheme("background-bg-accent")
	colAccentSoft = dtheme("state-bg-info")
	colGreen = dtheme("state-fg-success")
	colGreenBg = dtheme("state-bg-success")
	colRed = dtheme("state-fg-danger")
	colRedBg = dtheme("state-bg-danger")
	colAmber = dtheme("state-fg-warning")
	colAmberBg = dtheme("state-bg-warning")
	colCodeBg = dtheme("background-stronger")
	colCodeHead = dtheme("background-bg-layer-01")
	colCodeText = dtheme("text-strong")
	colCodeMuted = dtheme("text-weak")
	colReasonBg = dtheme("background-bg-layer-01")

	colBgBase = dtheme("background-bg-base")
	colBgDeep = dtheme("background-bg-deep")
	colSurface = dtheme("surface-raised-stronger-non-alpha")
	colLayer1 = dtheme("background-bg-layer-01")
	colLayer2 = dtheme("background-bg-layer-02")
	colLayer3 = dtheme("background-bg-layer-03")
	colHover = dtheme("surface-raised-base-hover")
	colContrast = dtheme("background-bg-contrast")
	colSubmit = dtheme("background-bg-icon-button-contrast")
	colSubmitText = dtheme("text-text-inverse")
	colFocus = dtheme("border-border-focus")
	colBorderStrong = dtheme("border-border-strong")
	colIconMuted = dtheme("icon-icon-muted")
	colIconFaint = dtheme("icon-icon-faint")
	colBlueBg = dtheme("state-bg-info")
	colBlueFg = dtheme("state-fg-info")
	colYellowIcon = dtheme("icon-warning-base")

	synComment = dtheme("syntax-comment")
	synString = dtheme("syntax-string")
	synKeyword = dtheme("syntax-keyword")
	synProperty = dtheme("syntax-property")
	synType = dtheme("syntax-type")
	synConstant = dtheme("syntax-constant")
	synPunctu = dtheme("syntax-punctuation")
	synVariable = dtheme("syntax-variable")
	synInfo = dtheme("syntax-info")

	colScrollThumb = mix(colBgBase, colInk, 0.22)
	colScrollThumbDrag = mix(colBgBase, colInk, 0.40)
	colSubmitHover = mix(colSubmit, colSubmitText, 0.14)
	colErrorBorder = dtheme("state-border-danger")
	colWarnBorder = dtheme("state-border-warning")
	colWarnText = dtheme("state-fg-warning")
}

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
		registerDesktopFonts()
	})
}

// registerDesktopFonts loads the fonts embedded from OpenCode's native desktop
// app (Inter for UI text, OpenMono for code) into GDI+'s private collection.
func registerDesktopFonts() {
	var report strings.Builder
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"InterVariable.ttf", embeddedInter},
		{"CommitMono-400-Regular.ttf", embeddedCommitMono},
		{"CommitMono-700-Regular.ttf", embeddedCommitMonoBold},
	} {
		path := writeEmbeddedAsset(f.name, f.data)
		if path == "" {
			report.WriteString(f.name + ": extract failed\n")
			continue
		}
		p, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			continue
		}
		var names [512]C.wchar_t
		added := C.gp_register_font_file((*C.wchar_t)(unsafe.Pointer(p)), &names[0], 512)
		report.WriteString(f.name + ": " + itoa(int(added)) + " families " + utf16ToString(names[:]) + "\n")
	}
	if os.Getenv("OPENCODE_WIN7_DEBUG_FONTS") != "" {
		_ = os.WriteFile(filepath.Join(os.TempDir(), "opencode-win7-fonts.txt"), []byte(report.String()), 0o644)
	}
}

func utf16ToString(buf []C.wchar_t) string {
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	out := make([]rune, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, rune(buf[i]))
	}
	return string(out)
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

func (g *Graphics) clear(c uint32) { C.gp_gfx_clear(g.ptr, C.uint32_t(c)) }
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

// image draws a PNG/ICO file (GDI+ built-in codec) into the given rectangle.
func (g *Graphics) image(path string, x, y, w, h float32) bool {
	if path == "" {
		return false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	return C.gp_image_draw(g.ptr, (*C.wchar_t)(unsafe.Pointer(p)), C.float(x), C.float(y), C.float(w), C.float(h)) != 0
}

// gpImage is a decoded GDI+ image (PNG/JPEG/GIF/BMP/TIFF/ICO) kept open for
// the files pane's image preview so repaints do not re-decode the file.
type gpImage struct {
	ptr  unsafe.Pointer
	w, h int
}

// openGPImage decodes an image file through the GDI+ built-in codecs.
func openGPImage(path string) *gpImage {
	if path == "" {
		return nil
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	var w, h C.int
	ptr := C.gp_image_open((*C.wchar_t)(unsafe.Pointer(p)), &w, &h)
	if ptr == nil || w <= 0 || h <= 0 {
		if ptr != nil {
			C.gp_image_close(ptr)
		}
		return nil
	}
	return &gpImage{ptr: ptr, w: int(w), h: int(h)}
}

func (im *gpImage) free() {
	if im != nil && im.ptr != nil {
		C.gp_image_close(im.ptr)
		im.ptr = nil
	}
}

// drawGPImage paints a decoded image scaled into the given rectangle with
// high-quality bicubic resampling.
func (g *Graphics) drawGPImage(im *gpImage, x, y, w, h float32) bool {
	if im == nil || im.ptr == nil {
		return false
	}
	return C.gp_image_paint(g.ptr, im.ptr, C.float(x), C.float(y), C.float(w), C.float(h)) != 0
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

// advance measures the tight glyph advance of s with the GDI+ typographic
// format (no layout padding), used to align highlight boxes with
// proportionally drawn UI text.
func (g *Graphics) advance(f *Font, s string) float32 {
	if f == nil || f.ptr == nil || s == "" {
		return 0
	}
	u := utf16(s)
	if len(u) <= 1 {
		return 0
	}
	return float32(C.gp_text_advance(g.ptr, f.ptr, (*C.wchar_t)(unsafe.Pointer(&u[0])), C.int(len(u)-1)))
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

// atoiSafe parses a decimal integer, returning -1 when s is not a valid number.
func atoiSafe(s string) int {
	if s == "" {
		return -1
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
		if n > 1<<30 {
			return -1
		}
	}
	return n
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

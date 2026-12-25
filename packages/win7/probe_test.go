//go:build windows

package main

import (
	"image/png"
	"os"
	"testing"
)

func TestProbe(t *testing.T) {
	dib := newDIB(900, 420)
	defer dib.free()
	g := newGraphics(dib.hdc, false)
	defer g.free()
	g.clear(0xFFF3F4F6)
	g.fillRound(40, 40, 360, 140, 18, colAccent)
	g.fillRound(440, 40, 400, 140, 18, colWhite)
	g.strokeRound(440, 40, 400, 140, 18, colLine, 1.5)
	g.fillEllipse(470, 70, 80, 80, colGreen)
	g.polygon([]float32{600, 80, 660, 110, 600, 140}, colAmber)
	g.arc(700, 110, 30, 0, 270, colAccent, 5)

	fh := font("Microsoft YaHei", 20, 1)
	fb := font("Segoe UI", 16, 0)
	fc := font("Consolas", 15, 0)
	g.text(fh, "OpenCode for Windows 7 你好", 60, 70, 320, 36, colWhite, 0, false)
	g.text(fb, "The quick brown fox jumps over the lazy dog", 460, 70, 360, 28, colInk, 0, false)
	g.text(fc, "func main() { fmt.Println(\"hi\") }", 460, 110, 360, 26, colInkSoft, 0, false)
	w, _ := g.measure(fb, "The quick brown fox")
	t.Logf("measure quick brown fox = %v", w)
	g.text(fh, "一段很长的中文标题会被省略号截断显示效果测试", 60, 220, 300, 36, colInk, 0, true)

	dib2 := newDIB(24, 24)
	defer dib2.free()
	// sample pixels around text to inspect padding
	g2 := newGraphics(dib.hdc, false)
	_ = g2
	f, _ := os.Create(`D:\myProject\opencode-win7\packages\win7\testdata\probe.png`)
	defer f.Close()
	png.Encode(f, dib.image())
}

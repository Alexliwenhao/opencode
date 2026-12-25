//go:build windows

package main

import (
	_ "embed"
	"os"
	"path/filepath"
)

// Assets taken verbatim from OpenCode's native desktop client (packages/desktop)
// by scripts/gen_from_desktop.py and embedded into the Windows 7 executable.
//
//go:embed assets/desktop/InterVariable.ttf
var embeddedInter []byte

//go:embed assets/desktop/CommitMono-400-Regular.otf
var embeddedCommitMono []byte

//go:embed assets/desktop/CommitMono-700-Regular.otf
var embeddedCommitMonoBold []byte

//go:embed assets/desktop/icon.png
var embeddedIconPNG []byte

func desktopAssetsDir() string {
	base := os.Getenv("OPENCODE_WIN7_HOME")
	if base == "" {
		base = filepath.Join(os.Getenv("LOCALAPPDATA"), "OpenCodeWin7")
	}
	dir := filepath.Join(base, "desktop-assets")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func writeEmbeddedAsset(name string, data []byte) string {
	dir := desktopAssetsDir()
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err == nil && st.Size() == int64(len(data)) {
		return path
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return ""
	}
	return path
}

// embeddedIconPath materialises the upstream icon.png for GDI+ to draw.
func embeddedIconPath() string {
	return writeEmbeddedAsset("icon.png", embeddedIconPNG)
}

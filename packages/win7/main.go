//go:build windows

package main

import (
	"flag"
	"os"
	"runtime"
)

func main() {
	runtime.LockOSThread()
	var (
		snapshot  = flag.String("snapshot", "", "render an off-screen preview PNG to this path and exit")
		snapW     = flag.Int("snapshot-width", 1280, "snapshot width")
		snapH     = flag.Int("snapshot-height", 800, "snapshot height")
		demo      = flag.Bool("demo", false, "use built-in demo data for the snapshot")
		snapView  = flag.String("snapshot-view", "", "snapshot state: welcome|sessions|workspace|reasoning|streaming|terminal|browser|automations|extensions|files|files-md|files-code|files-find|files-image|files-table|files-table-trunc|files-table-find")
		snapTheme = flag.String("theme", "", "snapshot theme id from upstream themes.json (e.g. oc-2, catppuccin, tokyonight)")
		snapDark  = flag.Bool("dark", false, "render the snapshot in dark mode")
		version   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *version {
		// In GUI mode stdout may not be attached; write to stderr as a fallback too.
		os.Stderr.WriteString("OpenCode Win7 Edition " + appVersion + "\n")
		return
	}
	if *snapshot != "" {
		if err := renderSnapshot(*snapshot, *snapW, *snapH, *demo, *snapView, *snapTheme, *snapDark); err != nil {
			os.Stderr.WriteString("snapshot error: " + err.Error() + "\n")
			os.Exit(1)
		}
		return
	}
	cfg := LoadConfig()
	os.Exit(runMain(cfg))
}

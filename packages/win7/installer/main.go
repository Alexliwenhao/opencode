//go:build windows

// OpenCode for Windows 7 installer / uninstaller.
//
// A self-contained GUI setup executable (Go 1.20 + Win32, no runtime needed)
// that embeds the portable payload (opencode-win7.exe, README, example config).
//
//	opencode-win7-setup.exe             install with confirmation dialogs
//	opencode-win7-setup.exe --silent    install without dialogs (no launch)
//	opencode-win7-setup.exe --uninstall uninstall with confirmation
//	opencode-win7-setup.exe --uninstall --silent
//
// Install location: %LOCALAPPDATA%\Programs\OpenCodeWin7
// Creates: Desktop shortcut, Start Menu shortcuts (app + uninstall),
//
//	HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCodeWin7
package main

import (
	"embed"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed all:payload
var payloadFS embed.FS

const (
	appName           = "OpenCode for Windows 7"
	appVersion        = "2.6.7-win7.1"
	exeName           = "opencode-win7.exe"
	uninstallKey      = `Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCodeWin7`
	shortcutName      = "OpenCode Win7.lnk"
	uninstallLnkName  = "卸载 OpenCode Win7.lnk"
	csidlPrograms     = 0x0002
	csidlDesktop      = 0x0010
	hkeyCurrentUser   = 0x80000001
	keyWrite          = 0x20006
	regSZ             = 1
	regDWORD          = 4
	mbYesNo           = 0x00000004
	mbIconQuestion    = 0x00000020
	mbIconInformation = 0x00000040
	mbIconWarning     = 0x00000030
	mbOK              = 0x00000000
	mbIDYes           = 6
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

// keep pins UTF-16 buffers passed to native functions for the lifetime of the
// (short-lived) installer process, so the GC cannot collect them while a
// uintptr argument is in flight.
var keep []any

func ptr(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(s)
	keep = append(keep, p)
	return uintptr(unsafe.Pointer(p))
}

func messageBox(text, caption string, flags uintptr) uintptr {
	r, _, _ := user32.NewProc("MessageBoxW").Call(0, ptr(text), ptr(caption), flags)
	return r
}

func installDir(override string) string {
	if override != "" {
		return filepath.Clean(override)
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.Getenv("USERPROFILE")
	}
	return filepath.Join(base, "Programs", "OpenCodeWin7")
}

func folderPath(csidl uint32) string {
	buf := make([]uint16, 260)
	r, _, _ := shell32.NewProc("SHGetFolderPathW").Call(0, uintptr(csidl), 0, 0, uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// ---- shortcuts (IShellLinkW + IPersistFile) ---------------------------------

type guid struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

func comCall(p uintptr, idx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(p))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	a := append([]uintptr{p}, args...)
	r, _, _ := syscall.SyscallN(fn, a...)
	return r
}

func createShortcut(lnk, target, args, workdir, desc, icon string) bool {
	ole32.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	defer ole32.NewProc("CoUninitialize").Call()
	clsidLink := guid{0x00021401, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidLink := guid{0x000214F9, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPF := guid{0x0000010b, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	var link uintptr
	hr, _, _ := ole32.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&clsidLink)), 0, 1, uintptr(unsafe.Pointer(&iidLink)), uintptr(unsafe.Pointer(&link)))
	if int32(hr) != 0 || link == 0 {
		return false
	}
	defer comCall(link, 2)         // Release
	comCall(link, 20, ptr(target)) // SetPath
	if workdir != "" {
		comCall(link, 9, ptr(workdir)) // SetWorkingDirectory
	}
	if desc != "" {
		comCall(link, 7, ptr(desc)) // SetDescription
	}
	if icon != "" {
		comCall(link, 17, ptr(icon), 0) // SetIconLocation
	}
	if args != "" {
		comCall(link, 11, ptr(args)) // SetArguments
	}
	var pf uintptr
	hr = comCall(link, 0, uintptr(unsafe.Pointer(&iidPF)), uintptr(unsafe.Pointer(&pf))) // QueryInterface
	if int32(hr) != 0 || pf == 0 {
		return false
	}
	defer comCall(pf, 2)             // Release
	hr = comCall(pf, 6, ptr(lnk), 1) // IPersistFile::Save
	return int32(hr) == 0
}

// ---- registry ---------------------------------------------------------------

func regSetString(hkey uintptr, name, value string) {
	u, _ := syscall.UTF16FromString(value)
	keep = append(keep, u)
	advapi32.NewProc("RegSetValueExW").Call(hkey, ptr(name), 0, regSZ,
		uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
}

func regSetDWORD(hkey uintptr, name string, value uint32) {
	v := value
	advapi32.NewProc("RegSetValueExW").Call(hkey, ptr(name), 0, regDWORD,
		uintptr(unsafe.Pointer(&v)), 4)
	runtime.KeepAlive(&v)
}

// ---- install ----------------------------------------------------------------

func runHidden(name, args string) {
	cmd := exec.Command(name, strings.Fields(args)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func extractPayload(dir string) error {
	return fs.WalkDir(payloadFS, "payload", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, "payload/")
		data, err := payloadFS.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), data, 0o644)
	})
}

func dirSizeKB(dir string) uint32 {
	var total int64
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, e := d.Info(); e == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return uint32(total / 1024)
}

func runInstall(silent bool, override string) int {
	dir := installDir(override)
	if !silent {
		msg := "将 " + appName + " " + appVersion + " 安装到：\r\n\r\n" + dir +
			"\r\n\r\n安装程序会创建桌面快捷方式、开始菜单快捷方式和卸载项。\r\n是否继续？"
		if messageBox(msg, appName+" 安装", mbYesNo|mbIconQuestion) != mbIDYes {
			return 0
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		if !silent {
			messageBox("无法创建安装目录：\r\n"+err.Error(), appName+" 安装", mbOK|mbIconWarning)
		}
		return 1
	}
	if err := extractPayload(dir); err != nil {
		if !silent {
			messageBox("写入程序文件失败：\r\n"+err.Error(), appName+" 安装", mbOK|mbIconWarning)
		}
		return 1
	}
	// Copy ourselves as uninstall.exe so the uninstall entry is self-contained.
	if self, err := os.Executable(); err == nil {
		if raw, e := os.ReadFile(self); e == nil {
			_ = os.WriteFile(filepath.Join(dir, "uninstall.exe"), raw, 0o644)
		}
	}
	target := filepath.Join(dir, exeName)
	icon := target
	desc := "OpenCode for Windows 7 — 原生 AI 编程助手"
	desktop := folderPath(csidlDesktop)
	programs := folderPath(csidlPrograms)
	if desktop != "" {
		_ = createShortcut(filepath.Join(desktop, shortcutName), target, "", dir, desc, icon)
	}
	if programs != "" {
		_ = createShortcut(filepath.Join(programs, shortcutName), target, "", dir, desc, icon)
		_ = createShortcut(filepath.Join(programs, uninstallLnkName), filepath.Join(dir, "uninstall.exe"),
			"--uninstall", dir, "卸载 "+appName, icon)
	}
	// Uninstall registry entry (per-user, no admin rights needed).
	var hkey uintptr
	if r, _, _ := advapi32.NewProc("RegCreateKeyExW").Call(hkeyCurrentUser, ptr(uninstallKey), 0, 0, 0,
		keyWrite, 0, uintptr(unsafe.Pointer(&hkey)), 0); r == 0 && hkey != 0 {
		regSetString(hkey, "DisplayName", appName)
		regSetString(hkey, "DisplayVersion", strings.TrimPrefix(appVersion, "v"))
		regSetString(hkey, "Publisher", "OpenCode Win7 Edition")
		regSetString(hkey, "InstallLocation", dir)
		regSetString(hkey, "DisplayIcon", icon)
		regSetString(hkey, "UninstallString", `"`+filepath.Join(dir, "uninstall.exe")+`" --uninstall`)
		regSetString(hkey, "QuietUninstallString", `"`+filepath.Join(dir, "uninstall.exe")+`" --uninstall --silent`)
		regSetDWORD(hkey, "NoModify", 1)
		regSetDWORD(hkey, "NoRepair", 1)
		regSetDWORD(hkey, "EstimatedSize", dirSizeKB(dir))
		advapi32.NewProc("RegCloseKey").Call(hkey)
	}
	if silent {
		return 0
	}
	if messageBox("安装完成！\r\n\r\n程序位置："+dir+"\r\n已创建桌面快捷方式、开始菜单快捷方式和卸载入口。\r\n\r\n是否立即启动 "+appName+"？",
		appName+" 安装", mbYesNo|mbIconInformation) == mbIDYes {
		shell32.NewProc("ShellExecuteW").Call(0, ptr("open"), ptr(target), 0, ptr(dir), 1)
	}
	return 0
}

// ---- uninstall --------------------------------------------------------------

func runUninstall(silent bool, override string) int {
	dir := override
	if dir == "" {
		if self, err := os.Executable(); err == nil {
			dir = filepath.Dir(self)
		}
	}
	if dir == "" {
		return 1
	}
	dir = filepath.Clean(dir)
	if !silent {
		if messageBox("确定要卸载 "+appName+" 吗？\r\n\r\n将删除程序文件、快捷方式和卸载项，但保留 %APPDATA%\\OpenCodeWin7 中的配置与会话记录。",
			appName+" 卸载", mbYesNo|mbIconQuestion) != mbIDYes {
			return 0
		}
	}
	// Stop a running instance so its files can be removed.
	runHidden("taskkill", "/IM "+exeName+" /F")
	desktop := folderPath(csidlDesktop)
	programs := folderPath(csidlPrograms)
	if desktop != "" {
		_ = os.Remove(filepath.Join(desktop, shortcutName))
	}
	if programs != "" {
		_ = os.Remove(filepath.Join(programs, shortcutName))
		_ = os.Remove(filepath.Join(programs, uninstallLnkName))
	}
	advapi32.NewProc("RegDeleteTreeW").Call(hkeyCurrentUser, ptr(uninstallKey))
	// Remove installed files except the running uninstaller itself.
	entries, _ := os.ReadDir(dir)
	self := filepath.Join(dir, "uninstall.exe")
	if exe, err := os.Executable(); err == nil && !strings.EqualFold(filepath.Clean(exe), self) {
		_ = os.Remove(self) // stale uninstaller copy
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if strings.EqualFold(full, self) {
			continue
		}
		_ = os.RemoveAll(full)
	}
	runningSelf := true
	if exe, err := os.Executable(); err == nil {
		runningSelf = strings.EqualFold(filepath.Clean(exe), self)
	}
	if !runningSelf {
		// Running from the installer copy elsewhere: remove the directory now.
		_ = os.RemoveAll(dir)
	}
	if !silent {
		messageBox("卸载完成。\r\n\r\n你的配置与会话记录仍保留在 %APPDATA%\\OpenCodeWin7。", appName+" 卸载", mbOK|mbIconInformation)
	}
	if runningSelf {
		// Schedule self-deletion of uninstall.exe and the now-empty directory
		// AFTER the summary dialog above was dismissed: while this process is
		// alive uninstall.exe stays locked, and it exits right after runUninstall
		// returns. The ping delay (~3 s) gives the OS time to release the file.
		// CmdLine is passed verbatim (with cmd.exe as argv[0], which cmd.exe
		// requires) because cmd.exe does not understand the backslash-escaped
		// quoting Go would apply to argv.
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		cmdline := `"` + comspec + `" /c ping -n 4 127.0.0.1 >nul & del /f /q "` + self + `" & rd /s /q "` + dir + `"`
		cmd := exec.Command(comspec)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: cmdline}
		_ = cmd.Start()
	}
	return 0
}

func main() {
	silent, uninstall := false, false
	dir := ""
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		switch strings.ToLower(args[i]) {
		case "--silent", "/silent", "/s":
			silent = true
		case "--uninstall", "/uninstall":
			uninstall = true
		case "--dir":
			if i+1 < len(args) {
				dir = args[i+1]
				i++
			}
		}
	}
	if uninstall {
		os.Exit(runUninstall(silent, dir))
	}
	os.Exit(runInstall(silent, dir))
}

// Package desktop 提供后台程序的托盘、单实例、开机自启。窗口是单独的程序 AY-Anime.exe。
package desktop

import (
	_ "embed"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed icon.ico
var icon []byte

const (
	title     = "AY-Anime"
	mutexName = `Local\AYAnimeCore`
	oldMutex  = `Local\ZhuiFanAssistant` // 1.x
	uiExe     = "AY-Anime.exe"
)

// Supported 表示有没有 Windows 外壳功能。
const Supported = true

// App 是托盘需要的回调。
type App struct {
	DataDir  string
	CheckNow func()
}

var mutex windows.Handle

func utf16Ptr(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

// First 判断是不是第一个实例。
func First() bool {
	var err error
	mutex, err = windows.CreateMutex(nil, false, utf16Ptr(mutexName))
	return err == nil // 已经有了，或者被安装程序占着
}

// OldRunning 判断 1.x 版（追番助手）是不是还在运行。
func OldRunning() bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, utf16Ptr(oldMutex))
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)
	return true
}

// Alert 弹出错误提示。
func Alert(text string) {
	_, _ = windows.MessageBox(0, utf16Ptr(text), utf16Ptr(title), windows.MB_OK|windows.MB_ICONERROR)
}

// OpenUI 打开界面程序；已经打开时它会自己把窗口显示到前面。
func OpenUI() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(exe), uiExe))
	if err := cmd.Start(); err != nil {
		log.Printf("无法打开界面：%v", err)
		return
	}
	_ = cmd.Process.Release()
}

var (
	quit     = make(chan struct{})
	quitOnce sync.Once
)

// waitTaskbar 等任务栏出来。刚登录时启动得比它早，这时放不进图标。
func waitTaskbar() bool {
	find := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowW")
	for i := range 600 {
		if h, _, _ := find.Call(uintptr(unsafe.Pointer(utf16Ptr("Shell_TrayWnd"))), 0); h != 0 {
			if i > 0 {
				time.Sleep(1500 * time.Millisecond)
			}
			return true
		}
		select {
		case <-quit:
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return true
}

// Run 显示托盘，直到用户选择退出。
func Run(a App) {
	setQuit(false)
	if !waitTaskbar() {
		return
	}
	runtime.LockOSThread()
	systray.Run(func() {
		systray.SetIcon(icon)
		systray.SetTooltip(title)
		systray.SetOnTapped(OpenUI)
		open := systray.AddMenuItem("打开 AY-Anime", "")
		check := systray.AddMenuItem("立刻检查更新", "")
		folder := systray.AddMenuItem("打开日志文件夹", "")
		systray.AddSeparator()
		exit := systray.AddMenuItem("退出", "退出后不再自动追番")
		go func() {
			for {
				select {
				case <-open.ClickedCh:
					OpenUI()
				case <-check.ClickedCh:
					a.CheckNow()
				case <-folder.ClickedCh:
					if err := windows.ShellExecute(0, utf16Ptr("open"), utf16Ptr(a.DataDir), nil, nil, windows.SW_SHOWNORMAL); err != nil {
						log.Printf("无法打开日志文件夹：%v", err)
					}
				case <-exit.ClickedCh:
					setQuit(true)
					systray.Quit()
					return
				}
			}
		}()
	}, func() {})
}

// Quit 让 Run 返回。
func Quit() {
	quitOnce.Do(func() { close(quit) })
	systray.Quit()
}

// StartQB 在 qBittorrent 没有运行时启动它。
func StartQB() bool {
	if running("qbittorrent.exe") {
		return false // 已在运行但连不上，多半是没启用 Web UI，由界面提示用户
	}
	var paths []string
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			if k, err := registry.OpenKey(root, `Software\qBittorrent`, registry.QUERY_VALUE|view); err == nil {
				if v, _, err := k.GetStringValue("InstallLocation"); err == nil && v != "" {
					paths = append(paths, filepath.Join(v, "qbittorrent.exe"))
				}
				k.Close()
			}
		}
	}
	for _, e := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(e); v != "" {
			paths = append(paths, filepath.Join(v, "qBittorrent", "qbittorrent.exe"))
		}
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		cmd := exec.Command(p)
		cmd.Dir = filepath.Dir(p)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
		if err := cmd.Start(); err != nil {
			log.Printf("启动 qBittorrent 失败：%v", err)
			return false
		}
		_ = cmd.Process.Release()
		time.Sleep(3 * time.Second)
		return true
	}
	return false
}

func running(name string) bool {
	s, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(s)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(s, &e); err == nil; err = windows.Process32Next(s, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) {
			return true
		}
	}
	return false
}

// RefreshIcons 让资源管理器丢掉缓存的图标重新读。Windows 按文件位置记图标，换了新版也照旧显示。
// 要由 64 位程序发、并等它送达：32 位的安装程序自己发，重新读出来的还是旧的。
func RefreshIcons() {
	const assocChanged, flush = 0x08000000, 0x1000
	windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(assocChanged, flush, 0, 0)
}

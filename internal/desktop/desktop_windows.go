// Package desktop 提供窗口、托盘、单实例、开机自启等 Windows 外壳。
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
	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed icon.ico
var icon []byte

const (
	title     = "追番助手"
	mutexName = `Local\ZhuiFanAssistant`
	eventName = `Local\ZhuiFanAssistantShow`
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName   = "ZhuiFan"
)

// Supported 表示有没有 Windows 外壳功能。
const Supported = true

// App 是外壳需要的回调。
type App struct {
	URL      func() string // 本机窗口的地址
	Tray     bool          // 启动时不显示窗口
	DataDir  string
	CheckNow func()
}

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	procSetFore   = user32.NewProc("SetForegroundWindow")
	procShow      = user32.NewProc("ShowWindow")
	procIsIconic  = user32.NewProc("IsIconic")
	procSendMsg   = user32.NewProc("SendMessageW")
	procLoadImage = user32.NewProc("LoadImageW")
	procSysParam  = user32.NewProc("SystemParametersInfoW")
	procDPI       = user32.NewProc("GetDpiForSystem")
	procSetPos    = user32.NewProc("SetWindowPos")
	kernel32      = windows.NewLazySystemDLL("kernel32.dll")
	procGetModule = kernel32.NewProc("GetModuleHandleW")

	mutex, showEvent windows.Handle
)

func utf16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

// First 判断是不是第一个实例；不是的话让已经在运行的那个显示窗口。
func First() bool {
	var err error
	showEvent, _ = windows.CreateEvent(nil, 0, 0, utf16(eventName))
	mutex, err = windows.CreateMutex(nil, false, utf16(mutexName))
	if err == windows.ERROR_ALREADY_EXISTS {
		_ = windows.SetEvent(showEvent)
		return false
	}
	return true
}

// Alert 弹出错误提示。
func Alert(text string) {
	_, _ = windows.MessageBox(0, utf16(text), utf16(title), windows.MB_OK|windows.MB_ICONERROR)
}

type window struct {
	mu   sync.Mutex
	hwnd uintptr
	app  App
}

// Run 显示托盘和窗口，直到用户选择退出。关闭窗口只是收到托盘，后台照常工作。
func Run(a App) {
	w := &window{app: a}
	if !a.Tray {
		go w.show()
	}
	if showEvent != 0 {
		go func() {
			for {
				if r, err := windows.WaitForSingleObject(showEvent, windows.INFINITE); err != nil || r != windows.WAIT_OBJECT_0 {
					return
				}
				go w.show()
			}
		}()
	}
	runtime.LockOSThread()
	systray.Run(func() {
		systray.SetIcon(icon)
		systray.SetTooltip(title)
		systray.SetOnTapped(func() { go w.show() })
		open := systray.AddMenuItem("打开追番助手", "")
		browser := systray.AddMenuItem("在浏览器中打开", "")
		check := systray.AddMenuItem("立刻检查更新", "")
		folder := systray.AddMenuItem("打开日志文件夹", "")
		systray.AddSeparator()
		quit := systray.AddMenuItem("退出", "退出后不再自动追番")
		go func() {
			for {
				select {
				case <-open.ClickedCh:
					go w.show()
				case <-browser.ClickedCh:
					openPath(a.URL())
				case <-check.ClickedCh:
					a.CheckNow()
				case <-folder.ClickedCh:
					openPath(a.DataDir)
				case <-quit.ClickedCh:
					systray.Quit()
					return
				}
			}
		}()
	}, func() {})
}

func openPath(p string) {
	if err := windows.ShellExecute(0, utf16("open"), utf16(p), nil, nil, windows.SW_SHOWNORMAL); err != nil {
		log.Printf("无法打开 %s：%v", filepath.Base(p), err)
	}
}

func (w *window) show() {
	w.mu.Lock()
	if h := w.hwnd; h != 0 {
		w.mu.Unlock()
		if h == 1 {
			return // 正在创建
		}
		if r, _, _ := procIsIconic.Call(h); r != 0 {
			procShow.Call(h, 9)
		}
		procSetFore.Call(h)
		return
	}
	w.hwnd = 1
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.hwnd = 0
		w.mu.Unlock()
	}()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	x, y, wd, ht := placement()
	v := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(w.app.DataDir, "webview"),
		WindowOptions: webview2.WindowOptions{
			Title: title, Width: uint(wd), Height: uint(ht), Center: true,
		},
	})
	if v == nil {
		// 没有 WebView2（少数精简版系统）：用浏览器打开。
		log.Printf("WebView2 不可用，改用浏览器打开界面")
		openPath(w.app.URL())
		return
	}
	defer v.Destroy()
	h := uintptr(v.Window())
	setIcon(h)
	w.mu.Lock()
	w.hwnd = h
	w.mu.Unlock()
	procSetPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(wd), uintptr(ht), 0x14) // 不改层级、不激活
	v.Navigate(w.app.URL())
	procSetFore.Call(h)
	v.Run()
}

// placement 算出窗口的位置和大小：按缩放比例放大，但不超出任务栏以外的屏幕区域。
func placement() (x, y, w, h int) {
	dpi := 96
	if procDPI.Find() == nil {
		if r, _, _ := procDPI.Call(); r > 0 {
			dpi = int(r)
		}
	}
	w, h = 1180*dpi/96, 820*dpi/96
	var area struct{ Left, Top, Right, Bottom int32 }
	if r, _, _ := procSysParam.Call(0x30, 0, uintptr(unsafe.Pointer(&area)), 0); r == 0 || area.Right <= area.Left || area.Bottom <= area.Top {
		return 0, 0, min(w, 1000), min(h, 700)
	}
	aw, ah := int(area.Right-area.Left), int(area.Bottom-area.Top)
	w, h = min(w, aw), min(h, ah)
	return int(area.Left) + (aw-w)/2, int(area.Top) + (ah-h)/2, w, h
}

func setIcon(h uintptr) {
	mod, _, _ := procGetModule.Call(0)
	for i, size := range []uintptr{16, 32} {
		// 图标资源名由打包工具设为 APP。
		img, _, _ := procLoadImage.Call(mod, uintptr(unsafe.Pointer(utf16("APP"))), 1, size, size, 0)
		if img != 0 {
			procSendMsg.Call(h, 0x80, uintptr(i), img)
		}
	}
}

// Autostart 读取或设置开机自启。
func Autostart(set *bool) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if set != nil {
		if *set {
			exe, err := os.Executable()
			if err == nil {
				err = k.SetStringValue(runName, `"`+exe+`" --tray`)
			}
			if err != nil {
				log.Printf("设置开机自启失败：%v", err)
			}
		} else if err := k.DeleteValue(runName); err != nil && err != registry.ErrNotExist {
			log.Printf("取消开机自启失败：%v", err)
		}
	}
	v, _, err := k.GetStringValue(runName)
	return err == nil && v != ""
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

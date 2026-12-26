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
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName   = "AY-Anime"
	oldRun    = "ZhuiFan"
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

func utf16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

// First 判断是不是第一个实例。
func First() bool {
	var err error
	mutex, err = windows.CreateMutex(nil, false, utf16(mutexName))
	return err != windows.ERROR_ALREADY_EXISTS
}

// OldRunning 判断 1.x 版（追番助手）是不是还在运行。
func OldRunning() bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, utf16(oldMutex))
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)
	return true
}

// Alert 弹出错误提示。
func Alert(text string) {
	_, _ = windows.MessageBox(0, utf16(text), utf16(title), windows.MB_OK|windows.MB_ICONERROR)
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

// Run 显示托盘，直到用户选择退出。
func Run(a App) {
	runtime.LockOSThread()
	systray.Run(func() {
		systray.SetIcon(icon)
		systray.SetTooltip(title)
		systray.SetOnTapped(OpenUI)
		open := systray.AddMenuItem("打开 AY-Anime", "")
		check := systray.AddMenuItem("立刻检查更新", "")
		folder := systray.AddMenuItem("打开日志文件夹", "")
		systray.AddSeparator()
		quit := systray.AddMenuItem("退出", "退出后不再自动追番")
		go func() {
			for {
				select {
				case <-open.ClickedCh:
					OpenUI()
				case <-check.ClickedCh:
					a.CheckNow()
				case <-folder.ClickedCh:
					if err := windows.ShellExecute(0, utf16("open"), utf16(a.DataDir), nil, nil, windows.SW_SHOWNORMAL); err != nil {
						log.Printf("无法打开日志文件夹：%v", err)
					}
				case <-quit.ClickedCh:
					systray.Quit()
					return
				}
			}
		}()
	}, func() {})
}

// Quit 让 Run 返回。
func Quit() { systray.Quit() }

// TakeOverAutostart 把 1.x 的开机自启换成新程序的。
func TakeOverAutostart() {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(oldRun); err == nil {
		on := true
		Autostart(&on)
		_ = k.DeleteValue(oldRun)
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

package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// 开机自启用“任务计划程序”里的一个任务：一登录就启动，不像 Run 键那样要排队；
// 之后每 5 分钟看一眼，后台程序意外停掉时再把它启动起来（还在运行时什么也不做）。
// 有的账号不准建“登录时”的任务，这时任务只管每 5 分钟看一眼，登录时启动交给 Run 键。
// 连任务都建不了时（例如被单位的策略禁止）只用 Run 键，没有自动恢复。

const (
	taskName = "AY-Anime"
	taskRev  = "1" // 任务的内容有变化时加一，升级后会重新登记
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runOff   = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runName  = "AY-Anime"
	oldRun   = "ZhuiFan"
	quitKey  = `Software\AY-Anime-Quit`
)

// 优先级默认是 7，连磁盘读写都排在别的程序后面；5 和平时打开的程序一样。
const taskXML = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Version>%[1]s</Version>
    <Author>AY-Anime</Author>
    <Description>登录 Windows 后在后台启动 AY-Anime，意外停掉时重新启动。可以在 AY-Anime 的设置里关掉。</Description>
  </RegistrationInfo>
  <Triggers>
    %[5]s
    <TimeTrigger>
      <Repetition><Interval>PT5M</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition>
      <StartBoundary>2026-01-01T00:00:00</StartBoundary>
      <Enabled>true</Enabled>
    </TimeTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author"><UserId>%[2]s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings><StopOnIdleEnd>false</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec><Command>%[3]s</Command><Arguments>--watch</Arguments><WorkingDirectory>%[4]s</WorkingDirectory></Exec>
  </Actions>
</Task>`

const logonXML = `<LogonTrigger><Enabled>true</Enabled><UserId>%s</UserId></LogonTrigger>`

func escape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func schtasks(args ...string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(dir, "schtasks.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Output()
}

type task struct {
	Rev     string    `xml:"RegistrationInfo>Version"`
	Logon   *struct{} `xml:"Triggers>LogonTrigger"`
	Enabled string    `xml:"Settings>Enabled"`
	Command string    `xml:"Actions>Exec>Command"`
}

func (t *task) on() bool { return t != nil && !strings.EqualFold(t.Enabled, "false") }

// readTask 读取已经登记的任务，没有时返回 nil。
func readTask() *task {
	b, err := schtasks("/query", "/tn", taskName, "/xml")
	if err != nil {
		return nil
	}
	// 声明里写着 UTF-16，实际输出是控制台的编码；要看的几项只有路径可能含中文，先按原样读。
	if i := bytes.Index(b, []byte("<Task")); i >= 0 {
		b = b[i:]
	}
	var t task
	d := xml.NewDecoder(bytes.NewReader(bytes.ToValidUTF8(b, []byte("?"))))
	d.Strict = false
	if err := d.Decode(&t); err != nil {
		log.Printf("读不懂开机启动任务：%v", err)
		return nil
	}
	return &t
}

func writeTask(logon bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	at := ""
	if logon {
		at = fmt.Sprintf(logonXML, escape(u.Uid))
	}
	s := fmt.Sprintf(taskXML, taskRev, escape(u.Uid), escape(exe), escape(filepath.Dir(exe)), at)
	b := binary.LittleEndian.AppendUint16(nil, 0xfeff)
	for _, c := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	f, err := os.CreateTemp("", "ay-anime-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	_, err = schtasks("/create", "/f", "/tn", taskName, "/xml", f.Name())
	var e *exec.ExitError
	if errors.As(err, &e) && len(e.Stderr) > 0 {
		return fmt.Errorf("%w：%s", err, bytes.TrimSpace(bytes.ToValidUTF8(e.Stderr, []byte("?"))))
	}
	return err
}

// runOn 判断 Run 键里有没有后台程序，并且没有在任务管理器的“启动应用”里关掉。
func runOn(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	// 同名的项也可能是连接端的图标（ay-tray.exe），那不归这里管。
	if v, _, err := k.GetStringValue(name); err != nil || v == "" || strings.Contains(strings.ToLower(v), "ay-tray.exe") {
		return false
	}
	o, err := registry.OpenKey(registry.CURRENT_USER, runOff, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer o.Close()
	b, _, err := o.GetBinaryValue(name)
	return err != nil || len(b) == 0 || b[0]&1 == 0
}

func setRun(v string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	_ = k.DeleteValue(oldRun)
	if v != "" {
		return k.SetStringValue(runName, v)
	}
	if err := k.DeleteValue(runName); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// Autostart 读取或设置开机自启。guard 表示意外停掉时会自动重新启动。
func Autostart(set *bool) (on, guard bool) {
	if set != nil {
		if *set {
			if err := writeTask(true); err != nil {
				log.Printf("建不了登录时启动的任务，改用普通的开机启动：%v", err)
				if err := writeTask(false); err != nil {
					log.Printf("也建不了定时检查的任务，意外停掉后不会自动重新启动：%v", err)
				}
				if exe, err := os.Executable(); err == nil {
					if err := setRun(`"` + exe + `" --tray`); err != nil {
						log.Printf("设置开机自启失败：%v", err)
					}
				}
			} else if err := setRun(""); err != nil {
				log.Printf("清理旧的开机启动项失败：%v", err)
			}
		} else {
			if readTask() != nil {
				if _, err := schtasks("/delete", "/f", "/tn", taskName); err != nil {
					log.Printf("取消开机自启失败：%v", err)
				}
			}
			if err := setRun(""); err != nil {
				log.Printf("取消开机自启失败：%v", err)
			}
		}
	}
	guard = readTask().on()
	return guard || runOn(runName), guard
}

// TakeOverAutostart 把以前版本的开机自启换成现在的任务，并让任务跟上程序的位置和版本。
func TakeOverAutostart() {
	t := readTask()
	exe, _ := os.Executable()
	run := runOn(runName) || runOn(oldRun)
	// 路径含中文时读出来的可能是乱码，这时多登记一次也没有坏处。
	if run && (!t.on() || t.Logon != nil || runOn(oldRun)) || t.on() && (t.Rev != taskRev || !strings.EqualFold(t.Command, exe)) {
		on := true
		Autostart(&on)
	}
}

// 用户在托盘里选了退出：这次登录期间不要再把它启动起来。用易失的注册表项记着，注销或关机后自动消失。
func setQuit(on bool) {
	if !on {
		_ = registry.DeleteKey(registry.CURRENT_USER, quitKey)
		return
	}
	const volatile = 1
	var h windows.Handle
	r, _, _ := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW").Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16Ptr(quitKey))),
		0, 0, volatile, windows.KEY_WRITE, 0, uintptr(unsafe.Pointer(&h)), 0)
	if r != 0 {
		log.Printf("记不下已退出：%v", syscall.Errno(r))
		return
	}
	_ = windows.RegCloseKey(h)
}

// QuitByUser 判断这次登录以后，用户是不是自己退出过。
func QuitByUser() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, quitKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

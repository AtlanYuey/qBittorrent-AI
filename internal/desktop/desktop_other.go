//go:build !windows

// Package desktop 提供窗口、托盘等 Windows 外壳。其他系统上只在前台运行，用于开发。
package desktop

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// App 是托盘需要的回调。
type App struct {
	DataDir  string
	CheckNow func()
}

// First 判断是不是第一个实例。
func First() bool { return true }

// Alert 显示错误。
func Alert(text string) { fmt.Fprintln(os.Stderr, text) }

// Run 一直运行到收到退出信号。
func Run(a App) {
	fmt.Println("已启动，数据在", a.DataDir)
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	<-c
}

// Supported 表示有没有 Windows 外壳功能。
const Supported = false

// Autostart 在非 Windows 上不可用。
func Autostart(*bool) (on, guard bool) { return false, false }

// StartQB 在非 Windows 上不可用。
func StartQB() bool { return false }

// OpenUI 在非 Windows 上不可用。
func OpenUI() {}

// OldRunning 在非 Windows 上不可用。
func OldRunning() bool { return false }

// Quit 让 Run 返回。
func Quit() { _ = syscall.Kill(os.Getpid(), syscall.SIGTERM) }

// QuitByUser 在非 Windows 上不可用。
func QuitByUser() bool { return false }

// TakeOverAutostart 在非 Windows 上不可用。
func TakeOverAutostart() {}

func RefreshIcons() {}

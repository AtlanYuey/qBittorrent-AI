// AY-Anime 的后台程序：自动找源、下载、配字幕，并给界面程序提供接口。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/desktop"
	"github.com/AtlanYuey/qBittorrent-AI/internal/engine"
	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
	"github.com/AtlanYuey/qBittorrent-AI/internal/web"
)

// version 在打包时写入。
var version = "dev"

func main() {
	tray := flag.Bool("tray", false, "启动后不打开界面")
	watch := flag.Bool("watch", false, "由开机启动任务启动：已经在运行，或者用户自己退出过，就什么也不做")
	auto := flag.String("autostart", "", "on 打开、off 关掉开机自启，然后退出。退出码 0 表示已打开并会自动恢复，3 表示只打开了开机自启，4 表示关着")
	icons := flag.Bool("icons", false, "让桌面和任务栏重新读取图标，然后退出。安装程序用")
	data := flag.String("data", "", "数据文件夹")
	port := flag.Int("port", 0, "临时使用的端口")
	flag.Parse()
	if *icons {
		desktop.RefreshIcons()
		return
	}
	if *auto == "on" || *auto == "off" {
		on := *auto == "on"
		switch on, guard := desktop.Autostart(&on); {
		case guard:
			os.Exit(0)
		case on:
			os.Exit(3)
		}
		os.Exit(4)
	}
	if *watch && desktop.QuitByUser() {
		return
	}
	if err := run(*tray || *watch, *data, *port); err != nil {
		log.Print(err)
		desktop.Alert("AY-Anime 无法启动：\n\n" + err.Error())
		os.Exit(1)
	}
}

func run(tray bool, dir string, port int) error {
	if !desktop.First() {
		if !tray {
			desktop.OpenUI()
		}
		return nil
	}
	if desktop.OldRunning() {
		return errors.New("旧版“追番助手”还在运行，请先在右下角托盘里把它退出")
	}
	moved := false
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(base, "AY-Anime")
		if moved, err = migrate(filepath.Join(base, "ZhuiFan"), dir); err != nil {
			return fmt.Errorf("搬移旧版数据失败：%w", err)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	closeLog := logTo(filepath.Join(dir, "ay-anime.log"))
	defer closeLog()
	log.Printf("AY-Anime %s 启动", version)
	desktop.TakeOverAutostart()

	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}
	c := cfg.Get()
	if port > 0 {
		c.Port = port
		if err := cfg.Set(c); err != nil {
			return err
		}
	}
	if err := netx.SetProxy(c.Proxy.Mode, c.Proxy.URL); err != nil {
		log.Printf("代理设置无效，暂不使用代理：%v", err)
		_ = netx.SetProxy("none", "")
	}
	t := tg.New(dir)
	e, err := engine.New(dir, cfg, t)
	if err != nil {
		return err
	}
	if moved {
		e.Log("good", "", "已从“追番助手”升级到 AY-Anime，在追的番、设置和登录都已保留")
	}
	e.StartQB = func() bool { return local(cfg.Get().QB.URL) && desktop.StartQB() }
	s := web.New(dir, cfg, e, t)
	s.Version = version
	s.Exit = desktop.Quit
	if desktop.Supported {
		s.Autostart = desktop.Autostart
	}
	if err := s.Listen(); err != nil {
		return err
	}
	defer s.Close()
	t.Start(c.TG.APIID, string(c.TG.APIHash))
	defer t.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	go trim(ctx)
	if !tray {
		desktop.OpenUI()
	}
	desktop.Run(desktop.App{DataDir: dir, CheckNow: func() { e.CheckNow("") }})
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	log.Print("已退出")
	return nil
}

// trim 让后台常驻时少占内存：多回收几次，并把空出来的还给系统。
func trim(ctx context.Context) {
	debug.SetGCPercent(40)
	for wait := 20 * time.Second; ; wait = 10 * time.Minute {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			debug.FreeOSMemory()
		}
	}
}

// local 判断 qBittorrent 是不是就在这台电脑上。
func local(raw string) bool {
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Hostname() == "localhost" || strings.HasPrefix(u.Hostname(), "127."))
}

func logTo(path string) func() {
	if st, err := os.Stat(path); err == nil && st.Size() > 4<<20 {
		_ = os.Remove(path + ".old")
		_ = os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return func() {}
	}
	// 窗口程序没有标准错误，写不进去也不影响日志文件。
	log.SetOutput(writers{f, os.Stderr})
	return func() { _ = f.Close() }
}

type writers []io.Writer

func (w writers) Write(b []byte) (int, error) {
	for _, x := range w {
		_, _ = x.Write(b)
	}
	return len(b), nil
}

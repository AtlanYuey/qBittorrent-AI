package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrate(t *testing.T) {
	base := t.TempDir()
	old, dir := filepath.Join(base, "ZhuiFan"), filepath.Join(base, "AY-Anime")
	put := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	get := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if ok, err := migrate(old, dir); ok || err != nil {
		t.Fatal("没有旧数据时不该搬", err)
	}
	put(filepath.Join(old, "config.json"), "cfg")
	put(filepath.Join(old, "state.json"), "state")
	put(filepath.Join(old, "telegram.session"), "tg")
	put(filepath.Join(old, "covers", "a"), "img")
	put(filepath.Join(old, "webview", "x"), "cache")
	put(filepath.Join(old, "zhuifan.log"), "log")
	put(filepath.Join(dir, "ui.json"), "界面程序可能先启动")
	if ok, err := migrate(old, dir); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for n, want := range map[string]string{"config.json": "cfg", "state.json": "state", "telegram.session": "tg", "covers/a": "img", "ay-anime.log.old": "log", "ui.json": "界面程序可能先启动"} {
		if got := get(filepath.Join(dir, n)); got != want {
			t.Errorf("%s：%q", n, got)
		}
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("旧文件夹还在")
	}
	// 已经有新设置时，不能被又装回来的旧版覆盖。
	put(filepath.Join(old, "config.json"), "旧的")
	if ok, _ := migrate(old, dir); ok || get(filepath.Join(dir, "config.json")) != "cfg" {
		t.Error("新设置被覆盖了")
	}
}

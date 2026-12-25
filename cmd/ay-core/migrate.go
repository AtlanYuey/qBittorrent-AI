package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// migrate 把 1.x（追番助手）的数据搬到新文件夹，返回这次是否真的搬了。
// config.json 最后才搬：中途断电的话，下次启动会接着搬剩下的。
func migrate(old, dir string) (bool, error) {
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if exists(filepath.Join(dir, "config.json")) || !exists(filepath.Join(old, "config.json")) {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	l, err := os.ReadDir(old)
	if err != nil {
		return false, err
	}
	names := []string{}
	for _, x := range l {
		switch x.Name() {
		case "webview", "config.json": // webview 是旧界面的浏览器缓存，不再需要
		default:
			names = append(names, x.Name())
		}
	}
	for _, n := range append(names, "config.json") {
		to := filepath.Join(dir, map[string]string{"zhuifan.log": "ay-anime.log.old", "zhuifan.log.old": "zhuifan.log.old"}[n])
		if to == dir {
			to = filepath.Join(dir, n)
		}
		if exists(to) {
			continue
		}
		if err := move(filepath.Join(old, n), to); err != nil {
			return false, err
		}
	}
	_ = os.RemoveAll(filepath.Join(old, "webview"))
	_ = os.Remove(old) // 只有空文件夹才删得掉
	return true, nil
}

// move 优先改名；跨磁盘或被占用时改为复制，原文件留着。
func move(from, to string) error {
	if os.Rename(from, to) == nil {
		return nil
	}
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(dst)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	})
}

package qbit

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// makeTorrent 生成一个小种子，返回内容和哈希。
func makeTorrent(name string, data []byte) ([]byte, string) {
	const piece = 16384
	var ps []byte
	for i := 0; i < len(data); i += piece {
		h := sha1.Sum(data[i:min(i+piece, len(data))])
		ps = append(ps, h[:]...)
	}
	info := fmt.Sprintf("d6:lengthi%de4:name%d:%s12:piece lengthi%de6:pieces%d:%se", len(data), len(name), name, piece, len(ps), ps)
	h := sha1.Sum([]byte(info))
	return []byte("d4:info" + info + "e"), hex.EncodeToString(h[:])
}

// 用真实的 qBittorrent 测试：QB_URL、QB_PASS、QB_DIR。
func TestLive(t *testing.T) {
	u := os.Getenv("QB_URL")
	if u == "" {
		t.Skip("没有设置 QB_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := New(u, "admin", "wrong", "").Version(ctx); !errors.Is(err, ErrAuth) {
		t.Errorf("密码错误应报 ErrAuth：%v", err)
	}
	c := New(u, "admin", os.Getenv("QB_PASS"), "")
	v, err := c.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("版本", v)

	dir := filepath.Join(os.Getenv("QB_DIR"), "2026-10", "FX 战士久留美")
	os.MkdirAll(dir, 0o755)
	data := []byte(strings.Repeat("qBittorrent test ", 5000))
	old := "[Group] Show - 01.mkv"
	os.WriteFile(filepath.Join(dir, old), data, 0o644)
	tor, hash := makeTorrent(old, data)
	_ = c.Delete(ctx, hash, false)
	time.Sleep(time.Second)
	if err := c.Add(ctx, "", tor, AddOptions{SavePath: dir, Category: "追番", Tags: []string{"追番助手", "x"}, Ratio: 2, SeedMinutes: 600}); err != nil {
		t.Fatal(err)
	}
	var tt Torrent
	for i := 0; i < 50; i++ {
		m, err := c.List(ctx, "追番助手")
		if err != nil {
			t.Fatal(err)
		}
		if tt = m[hash]; tt.Done() {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !tt.Done() || filepath.Clean(tt.SavePath) != dir {
		t.Fatalf("任务没有完成：%+v", tt)
	}
	f, err := c.Files(ctx, hash)
	if err != nil || len(f) != 1 || f[0].Name != old {
		t.Fatalf("%v %+v", err, f)
	}
	if err := c.RenameFile(ctx, hash, old, "FX 战士久留美 S01E01.mkv"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if _, err := os.Stat(filepath.Join(dir, "FX 战士久留美 S01E01.mkv")); err != nil {
		t.Error("改名没有生效：", err)
	}
	if err := c.Start(ctx, hash); err != nil {
		t.Error(err)
	}
	if err := c.Delete(ctx, hash, true); err != nil {
		t.Error(err)
	}
	time.Sleep(500 * time.Millisecond)
	if _, ok, _ := c.Get(ctx, hash); ok {
		t.Error("删除没有生效")
	}
}

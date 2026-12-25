package desktop

import (
	"os"
	"testing"
	"time"
)

// 装了 qBittorrent 但没运行时，应能找到并启动它。只在 QB_START=1 时运行。
func TestStartQB(t *testing.T) {
	if os.Getenv("QB_START") == "" {
		t.Skip("没有设置 QB_START")
	}
	if running("qbittorrent.exe") {
		t.Fatal("测试前 qBittorrent 不应在运行")
	}
	if !StartQB() {
		t.Fatal("没有启动成功")
	}
	for i := 0; !running("qbittorrent.exe"); i++ {
		if i > 20 {
			t.Fatal("启动后没有找到进程")
		}
		time.Sleep(500 * time.Millisecond)
	}
	if StartQB() {
		t.Error("已在运行时不应再启动")
	}
}

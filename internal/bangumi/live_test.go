package bangumi

import (
	"context"
	"os"
	"testing"
	"time"
)

// 只在 LIVE=1 时访问真实接口。
func TestLive(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("设置 LIVE=1 才访问真实接口")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	for _, n := range []string{"FX 战士久留美", "FX战士久留美", "FX戦士くるみちゃん", "FX Senshi Kurumi-chan", "重生者的魔法一定要特别 第二季", "葬送的芙莉莲"} {
		l, err := Search(ctx, n)
		if err != nil {
			t.Error(n, err)
			continue
		}
		t.Logf("—— %s：%d 个结果", n, len(l))
		for _, s := range l[:min(3, len(l))] {
			t.Logf("   %d %s | %s | %s %s", s.ID, s.NameCN, s.Name, s.Date, s.Platform)
		}
	}
	s, err := Get(ctx, 622288)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s total=%d eps=%d aliases=%q image=%s", s.Title(), s.Total, len(s.Episodes), s.Aliases, s.Image)
	if len(s.Episodes) > 1 {
		t.Logf("%+v … %+v", s.Episodes[0], s.Episodes[len(s.Episodes)-1])
	}
}

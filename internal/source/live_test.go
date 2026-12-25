package source

import (
	"context"
	"os"
	"testing"
	"time"
)

// 只在 LIVE=1 时访问真实站点。
func TestLive(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("设置 LIVE=1 才访问真实站点")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	items, errs := Fetch(ctx, Query{SubjectID: 622288, Names: []string{"FX战士久留美", "FX Senshi Kurumi-chan"}}, func(string) bool { return true })
	n := map[string]int{}
	for _, it := range items {
		n[it.Site]++
		if len(it.Hash) != 40 || it.Published.IsZero() {
			t.Errorf("缺少哈希或时间：%+v", it)
		}
	}
	t.Log(len(items), n, errs)
	for _, site := range Sites {
		l, errs := Fetch(ctx, Query{Names: []string{"FX战士久留美"}}, func(s string) bool { return s == site })
		withID, tor := 0, 0
		for _, it := range l {
			if it.SubjectID == 622288 {
				withID++
			}
			if it.Torrent != "" {
				tor++
			}
		}
		t.Logf("%s：%d 条，带番剧编号 %d，带种子地址 %d %v", site, len(l), withID, tor, errs)
		if len(l) == 0 && site != "Nyaa" {
			t.Errorf("%s 没有结果", site)
		}
	}
	if n["AnimeGarden"] == 0 || len(errs) > 0 {
		t.Fail()
	}
}

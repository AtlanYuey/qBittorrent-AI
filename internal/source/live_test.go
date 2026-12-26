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
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	h := NewHub()
	fresh := h.Latest(ctx, Builtin)
	for n, s := range h.Status() {
		t.Logf("最新发布 %s：%d 条 %s", n, s.Count, s.Err)
		if s.Count == 0 {
			t.Errorf("%s 没有内容", n)
		}
	}
	t.Logf("最新发布去重后 %d 条", len(fresh))
	if l := h.Latest(ctx, Builtin); len(l) > 10 {
		t.Errorf("马上再读一遍不该有这么多新的：%d", len(l))
	}
	q := Query{SubjectID: 622288, Names: []string{"FX战士久留美", "FX Senshi Kurumi-chan"}, Age: time.Hour}
	items, errs := h.Find(ctx, q, Builtin)
	n, only := map[string]int{}, map[string]int{}
	size := 0
	for _, it := range items {
		for _, s := range it.Sites {
			n[s]++
		}
		if len(it.Sites) == 1 {
			only[it.Site]++
		}
		if it.Size > 1 {
			size++
		}
		if len(it.Hash) != 40 || it.Published.IsZero() {
			t.Errorf("缺少哈希或时间：%+v", it)
		}
	}
	t.Logf("共 %d 条，知道大小的 %d 条；各站 %v；只在一个站有的 %v；出错 %v", len(items), size, n, only, errs)
	for _, s := range Builtin {
		if n[s.Name] == 0 && s.host() != "acg.rip" { // 它不给哈希，别的站上都有时不会单独出现
			t.Errorf("%s 没有搜到", s.Name)
		}
	}
	at := time.Now()
	if again, _ := h.Find(ctx, q, Builtin); len(again) != len(items) || time.Since(at) > time.Second {
		t.Errorf("第二次应直接用记下来的：%d %v", len(again), time.Since(at))
	}
}

func TestLiveProbe(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("设置 LIVE=1 才访问真实站点")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	for _, u := range []string{"https://nyaa.si/user/LoliHouse", "https://mikanani.me/RSS/Classic", "share.dmhy.org/topics/list/team_id/604", "https://share.dmhy.org/topics/rss/rss.xml?keyword={q}", "acg.rip", "https://pypi.org/"} {
		s, l, err := Probe(ctx, u)
		t.Logf("%s → %q %s 搜索 %q %d 条 %v", u, s.Name, s.Latest, s.Search, len(l), err)
	}
}

package engine

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestNews(t *testing.T) {
	old := newsGather
	newsGather = 150 * time.Millisecond
	defer func() { newsGather = old }()
	e, at := newEngine(t, "2026-12-26 20:00")
	c := e.cfg.Get()
	c.Subtitle.Enabled = false
	if err := e.cfg.Set(c); err != nil {
		t.Fatal(err)
	}
	add := func(id, name string, n float64, pub string) {
		e.save(func(s *State) {
			if s.Shows[id] == nil {
				s.Shows[id] = &Show{ID: id, Name: name, Eps: map[string]*Ep{}}
			}
			s.Shows[id].Eps[EpKey(n)] = &Ep{N: n, State: EpDone, Published: at(pub)}
		})
		e.subtitle(t.Context(), id, n, true)
	}
	get := func(after int64) NewsText { return e.WaitNews(t.Context(), after, 50*time.Millisecond) }
	want := func(after int64, w NewsText) {
		t.Helper()
		if g := get(after); g != w {
			t.Errorf("%d 之后：%+v，应为 %+v", after, g, w)
		}
	}

	want(-1, NewsText{})
	want(0, NewsText{})
	add("a", "甲", 1, "2026-12-01 20:00") // 补下的旧集不说
	want(0, NewsText{})
	add("a", "甲", 12, "2026-12-26 19:50")
	want(0, NewsText{1, "甲", "第 12 集可以看了"})
	want(-1, NewsText{Last: 1}) // 刚装好的连接端不补以前的
	want(9, NewsText{Last: 1})  // 主端的数据重建过
	add("a", "甲", 12, "2026-12-26 19:55")
	want(1, NewsText{Last: 1}) // 换了版本，不再说一遍
	add("a", "甲", 13, "2026-12-26 19:50")
	want(0, NewsText{2, "甲", "第 12-13 集可以看了"})

	// 挂着等的时候来了两部，并成一条。
	got := make(chan NewsText, 1)
	go func() { got <- e.WaitNews(context.Background(), 2, 5*time.Second) }()
	time.Sleep(50 * time.Millisecond)
	add("b", "乙", 3, "2026-12-26 19:50")
	add("c", "丙", 7.5, "2026-12-26 19:50")
	select {
	case g := <-got:
		if w := (NewsText{4, "2 部番有新集可以看了", "丙 第 07.5 集\n乙 第 03 集"}); g != w {
			t.Errorf("%+v，应为 %+v", g, w)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("没有等到")
	}

	e.save(func(s *State) { delete(s.Shows, "c") })
	want(2, NewsText{4, "乙", "第 03 集可以看了"}) // 不追了的不提
	for i := range 6 {
		add(fmt.Sprint("x", i), fmt.Sprint("番", i), 1, "2026-12-26 19:50")
	}
	want(4, NewsText{10, "6 部番有新集可以看了", "番5 第 01 集\n番4 第 01 集\n番3 第 01 集\n还有 3 部"})
	for i := range 120 {
		add("long", "长", float64(i), "2026-12-26 19:50")
	}
	e.db.view(func(s *State) {
		if len(s.News) != newsKeep || s.lastNews() != 130 {
			t.Errorf("留了 %d 条，最新 %d", len(s.News), s.lastNews())
		}
	})
	// 客户端走了就不再等。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if g := e.WaitNews(ctx, 130, time.Hour); g != (NewsText{Last: 130}) {
		t.Errorf("%+v", g)
	}
}

package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

func TestDayOf(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	for _, c := range []struct {
		at   string
		end  int
		want string
	}{
		{"2026-12-26 01:30", 26, "2026-12-25 25:30"}, {"2026-12-26 02:00", 26, "2026-12-26 02:00"},
		{"2026-12-26 05:59", 30, "2026-12-25 29:59"}, {"2026-12-26 06:00", 30, "2026-12-26 06:00"},
		{"2026-12-26 00:10", 24, "2026-12-26 00:10"}, {"2027-01-01 00:10", 30, "2026-12-31 24:10"},
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.at, cst)
		d, clock := DayOf(at.UTC(), c.end, cst)
		if got := d.Format("2006-01-02") + " " + clock; got != c.want {
			t.Errorf("%s 按 %d 点算：%s，应为 %s", c.at, c.end, got, c.want)
		}
	}
}

func newEngine(t *testing.T, now string) (*Engine, func(string) time.Time) {
	t.Helper()
	cst := time.FixedZone("CST", 8*3600)
	at := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02 15:04", s, cst); return x }
	dir := t.TempDir()
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(dir, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return at(now) }
	return e, at
}

func TestDays(t *testing.T) {
	e, at := newEngine(t, "2026-12-26 20:00")
	ep := func(n float64, pub, added, state, sub string) *Ep {
		x := &Ep{N: n, State: state, Published: at(pub), Added: at(added), Progress: 0.4, Sub: Sub{State: sub}}
		x.Born = born(x.Published, x.Added)
		return x
	}
	e.save(func(s *State) {
		// 上周和昨天 25:30 各更新一集：只列最新的那一集。
		s.Shows["a"] = &Show{ID: "a", Name: "甲", Eps: map[string]*Ep{
			"11": ep(11, "2026-12-19 01:30", "2026-12-19 01:36", EpDone, SubEmbedded), "12": ep(12, "2026-12-26 01:30", "2026-12-26 01:36", EpDone, SubEmbedded)}}
		// 今天刚出、还在下载；之后又补下了旧的第 1 集，不影响排在哪天。
		s.Shows["b"] = &Show{ID: "b", Name: "乙", Eps: map[string]*Ep{
			"1": ep(1, "2026-10-10 23:00", "2026-12-26 19:58", EpDone, SubHard), "12": ep(12, "2026-12-25 22:50", "2026-12-25 22:55", EpDownloading, SubNone)}}
		// 今天才开始追，一次补齐三集。
		s.Shows["c"] = &Show{ID: "c", Name: "丙", Eps: map[string]*Ep{
			"1": ep(1, "2026-10-10 23:00", "2026-12-26 12:00", EpDone, SubHard), "2": ep(2, "2026-10-17 23:00", "2026-12-26 12:00", EpDone, SubHard), "3": ep(3, "2026-10-24 23:00", "2026-12-26 12:00", EpDone, SubHard)}}
		// 今天更新，缺字幕。
		s.Shows["d"] = &Show{ID: "d", Name: "丁", Eps: map[string]*Ep{"7": ep(7, "2026-12-26 18:00", "2026-12-26 18:05", EpDone, SubWaiting), "8": {N: 8, State: EpWaiting}}}
		// 早就完结的也列，排在最后，写上年份。
		s.Shows["e"] = &Show{ID: "e", Name: "戊", Finished: true, Eps: map[string]*Ep{"12": ep(12, "2025-12-20 22:00", "2025-12-20 22:05", EpDone, SubEmbedded)}}
		// 一集都没有的不列。
		s.Shows["f"] = &Show{ID: "f", Name: "己", Eps: map[string]*Ep{"1": {N: 1, State: EpWaiting}}}
	})
	var got []string
	for _, d := range e.Days() {
		for _, r := range d.Rows {
			got = append(got, fmt.Sprintf("%s(%d) %s %s %s %s", d.Title, d.Ago, r.Name, r.Eps, r.Clock, r.State))
		}
	}
	want := []string{
		"12月26日 周六(0) 丁 07 18:00 sub",
		"12月26日 周六(0) 丙 01-03 12:00 ready",
		"12月25日 周五(1) 甲 12 25:30 ready",
		"12月25日 周五(1) 乙 12 22:50 down",
		"2025年12月20日 周六(371) 戊 12 22:00 ready",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("得到\n%s\n应为\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// 各站的最新发布里出现在追的番时，马上检查它；没有关系的不动。
func TestFeeds(t *testing.T) {
	e, at := newEngine(t, "2026-12-26 20:00")
	later := at("2026-12-26 23:00")
	e.save(func(s *State) {
		s.Shows["a"] = &Show{ID: "a", Name: "葬送的芙莉莲", Subject: bangumi.Subject{ID: 1, NameCN: "葬送的芙莉莲"}, Eps: map[string]*Ep{}, NextCheck: later}
		s.Shows["b"] = &Show{ID: "b", Name: "孤独摇滚", Subject: bangumi.Subject{ID: 2, NameCN: "孤独摇滚"}, Eps: map[string]*Ep{}, NextCheck: later}
	})
	n, asked := 0, 0
	e.Latest = func(_ context.Context, sites []source.Site) []source.Item {
		n++
		asked = len(sites)
		title := "[ANi] 葬送的芙莉莲 - 05 [1080P][Baha]"
		return []source.Item{{Hash: strings.Repeat("a", 40), Title: title, Info: release.Parse(title)}}
	}
	e.feeds(context.Background())
	e.feeds(context.Background()) // 间隔没到，不再读
	if n != 1 || asked != len(source.Builtin) {
		t.Errorf("读了 %d 次，每次 %d 个站", n, asked)
	}
	if !e.show("a").NextCheck.IsZero() || !e.show("b").NextCheck.Equal(later) {
		t.Error("应只检查有新发布的那一部", e.show("a").NextCheck, e.show("b").NextCheck)
	}
	if e.searchAge(e.show("b")) != time.Hour {
		t.Error("平时不该频繁搜索")
	}
	e.CheckNow("b")
	if e.searchAge(e.show("b")) != time.Minute || e.searchAge(e.show("b")) == time.Minute {
		t.Error("用户点了检查时应重新搜一次，且只有一次")
	}
}

// 人在西班牙：北京早上 6 点是当地 23 点，这时还没睡，表不能提前翻到新的一天。
func TestDaysAbroad(t *testing.T) {
	e, at := newEngine(t, "2026-12-26 20:00")
	cet := time.FixedZone("CET", 3600)
	e.save(func(s *State) {
		s.Shows["a"] = &Show{ID: "a", Name: "甲", Eps: map[string]*Ep{
			"1": {N: 1, State: EpDone, Born: at("2026-12-25 23:00"), Sub: Sub{State: SubHard}}}}
		s.Shows["b"] = &Show{ID: "b", Name: "乙", Eps: map[string]*Ep{
			"2": {N: 2, State: EpDone, Born: at("2026-12-26 06:10"), Sub: Sub{State: SubHard}}}}
	})
	look := func(now string) string {
		e.now = func() time.Time { return at(now).In(cet) }
		var l []string
		for _, d := range e.Days() {
			for _, r := range d.Rows {
				l = append(l, fmt.Sprintf("%d:%s@%s", d.Ago, r.Eps, r.Clock))
			}
		}
		return strings.Join(l, " ")
	}
	for now, want := range map[string]string{
		"2026-12-26 06:30": "0:02@30:10 0:01@23:00", // 当地 25 日 23:30
		"2026-12-26 07:30": "0:02@06:10 1:01@23:00", // 当地 26 日 0:30
		"2026-12-26 23:30": "0:02@06:10 1:01@23:00",
	} {
		if got := look(now); got != want {
			t.Errorf("北京时间 %s：%s，应为 %s", now, got, want)
		}
	}
}

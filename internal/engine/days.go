package engine

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// born 决定一集算哪一天的更新。刚发布的按发布时间；补下的旧集按加入的时间。
func born(published, added time.Time) time.Time {
	if !published.IsZero() && published.Before(added) && added.Sub(published) < 48*time.Hour {
		return published
	}
	return added
}

// DayRow 是更新表里的一行：一部番在这一天更新了哪几集。
type DayRow struct {
	Show     string    `json:"show"`
	Name     string    `json:"name"`
	Image    string    `json:"image"`
	Eps      string    `json:"eps"` // 12、01-11
	N        []float64 `json:"n"`
	At       time.Time `json:"at"`
	Clock    string    `json:"clock"` // 25:30 这样的写法
	State    string    `json:"state"` // ready=可以看、sub=缺字幕、down=下载中、wait=还没拿到、soon=预计今天更新、error
	Progress float64   `json:"progress"`
	Late     bool      `json:"late"` // 补下的旧集
	Note     string    `json:"note"`
}

// Day 是更新表里的一天。
type Day struct {
	Date  string   `json:"date"`  // 2026-12-26
	Title string   `json:"title"` // 12月26日 周六
	Ago   int      `json:"ago"`   // 0 是今天，1 是昨天
	Rows  []DayRow `json:"rows"`
}

// DayOf 返回某个时刻算哪一天，以及当天的钟点。end 为 26 时，凌晨 1:30 写成前一天的 25:30。
func DayOf(t time.Time, end int, loc *time.Location) (day time.Time, clock string) {
	t = t.In(loc)
	y, m, d := t.Date()
	h := t.Hour()
	if h < end-24 {
		d--
		h += 24
	}
	return time.Date(y, m, d, 0, 0, 0, 0, loc), fmt.Sprintf("%02d:%02d", h, t.Minute())
}

const dayBack = 14 // 更新表列出最近多少天

// Days 列出最近每天更新了哪些番。
func (e *Engine) Days() []Day {
	c, now := e.cfg.Get(), e.now()
	loc := c.Zone()
	today, _ := DayOf(now, c.DayEnd, loc)
	// 北京早上 6 点时西班牙才 23 点，等当地也过了零点再翻到新的一天。
	y, m, dd := now.Date()
	if here := time.Date(y, m, dd, 0, 0, 0, 0, loc); here.Before(today) {
		today = here
	}
	ago := func(day time.Time) int { return int(math.Round(today.Sub(day).Hours() / 24)) }
	days := map[int]*Day{}
	at := func(n int) *Day {
		if days[n] == nil {
			d := today.AddDate(0, 0, -n)
			days[n] = &Day{Date: d.Format("2006-01-02"), Ago: n, Title: fmt.Sprintf("%d月%d日 周%s", d.Month(), d.Day(), []string{"日", "一", "二", "三", "四", "五", "六"}[d.Weekday()])}
		}
		return days[n]
	}
	at(0)
	at(1)
	e.db.view(func(s *State) {
		for id, sh := range s.Shows {
			rows := map[string]*DayRow{}
			base := DayRow{Show: id, Name: sh.Name, Image: sh.Subject.Image}
			var last *Ep // 最近一次正常更新的
			for _, x := range sh.Sorted() {
				if x.State != EpDownloading && x.State != EpDone && x.State != EpError {
					continue
				}
				t := x.Born
				if t.IsZero() {
					t = born(x.Published, x.Added)
				}
				late := x.Added.Sub(x.Published) >= 48*time.Hour && t.Sub(x.Published) >= 48*time.Hour
				if !late && (last == nil || x.N > last.N) {
					last = x
				}
				day, clock := DayOf(t, c.DayEnd, loc)
				n := ago(day)
				if n >= dayBack {
					continue
				}
				if n < 0 { // 还没翻页时出的，先放在今天，钟点接着往上数
					h, m := 0, 0
					_, _ = fmt.Sscanf(clock, "%d:%d", &h, &m)
					n, clock = 0, fmt.Sprintf("%02d:%02d", h-24*n, m)
				}
				r := DayRow{State: "ready", At: t, Clock: clock, Late: late, Progress: x.Progress, Note: x.Note}
				switch {
				case x.State == EpDownloading && x.Old == nil:
					r.State = "down"
				case x.State == EpError:
					r.State = "error"
				case x.Sub.State == SubNone, x.Sub.State == SubWaiting, x.Sub.State == SubFailed:
					if c.Subtitle.Enabled {
						r.State = "sub"
					}
				}
				// 同一天、同样情况的几集合成一行。
				k := fmt.Sprint(n, r.State, late)
				if o := rows[k]; o != nil {
					o.N = append(o.N, x.N)
					o.Progress = min(o.Progress, r.Progress)
					if t.After(o.At) {
						o.At, o.Clock = t, clock
					}
					continue
				}
				r.Show, r.Name, r.Image, r.N = base.Show, base.Name, base.Image, []float64{x.N}
				rows[k] = &r
			}
			for k, r := range rows {
				var n int
				_, _ = fmt.Sscan(k, &n)
				r.Eps = EpRanges(r.N)
				d := at(n)
				d.Rows = append(d.Rows, *r)
			}
			if sh.Paused || sh.Finished {
				continue
			}
			// 今天该更新、昨天该更新却还没拿到的。
			for _, p := range sh.Subject.Episodes {
				if x := sh.Eps[EpKey(p.Ep)]; p.Ep < sh.From || x != nil && x.State != EpWaiting && x.State != "" {
					continue
				}
				var when, due time.Time
				clock := ""
				if last != nil && p.Ep == last.N+1 {
					t := last.Born
					if t.IsZero() {
						t = born(last.Published, last.Added)
					}
					due = t.AddDate(0, 0, 7)
					when, clock = DayOf(due, c.DayEnd, loc)
					if a, err := time.ParseInLocation("2006-01-02", p.AirDate, loc); err == nil && a.Sub(when).Abs() > 36*time.Hour {
						when, clock, due = a, "", time.Time{} // 停播、改档时以公布的日期为准
					}
				} else if a, err := time.ParseInLocation("2006-01-02", p.AirDate, loc); err == nil {
					when = a
				} else {
					continue
				}
				n := ago(when)
				if n < 0 || n > 1 {
					continue
				}
				r := base
				r.State, r.N, r.Eps, r.Clock, r.At = "soon", []float64{p.Ep}, EpLabel(p.Ep), clock, when
				if n == 0 && now.Before(due.Add(30*time.Minute)) {
					// 还没到平常更新的时间
				} else if x := sh.Eps[EpKey(p.Ep)]; x != nil && x.Note != "" {
					r.State, r.Note = "wait", x.Note
				} else if n > 0 {
					r.State = "wait"
				}
				d := at(n)
				d.Rows = append(d.Rows, r)
				break
			}
		}
	})
	out := []Day{}
	for _, d := range days {
		sort.Slice(d.Rows, func(a, b int) bool {
			x, y := d.Rows[a], d.Rows[b]
			if p, q := x.State == "soon" || x.State == "wait", y.State == "soon" || y.State == "wait"; p != q {
				return q
			}
			if x.Late != y.Late {
				return y.Late
			}
			if x.Clock != y.Clock {
				return x.Clock < y.Clock
			}
			if x.Name != y.Name {
				return x.Name < y.Name
			}
			return x.Eps < y.Eps
		})
		if d.Rows == nil {
			d.Rows = []DayRow{}
		}
		out = append(out, *d)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Ago < out[b].Ago })
	return out
}

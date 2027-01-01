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

// DayRow 是“最近更新”里的一行：一部番最近一次更新了哪一集。
type DayRow struct {
	Show     string    `json:"show"`
	Name     string    `json:"name"`
	Image    string    `json:"image"`
	Eps      string    `json:"eps"` // 12；同一天到了好几集时是 01-11
	At       time.Time `json:"at"`
	Clock    string    `json:"clock"` // 真实的钟点，例如 01:30
	Real     string    `json:"real"`  // 实际日期和所在的那天不同时写出来，例如 1月1日
	State    string    `json:"state"` // ready=可以看、sub=缺字幕、down=下载中、error
	Progress float64   `json:"progress"`
	Note     string    `json:"note"`
	Seen     bool      `json:"seen"` // 这一行的集数都看过了
}

// Day 是“最近更新”里的一天。
type Day struct {
	Date  string   `json:"date"`  // 2026-12-26
	Title string   `json:"title"` // 12月26日 周六
	Ago   int      `json:"ago"`   // 0 是今天，1 是昨天
	Rows  []DayRow `json:"rows"`
}

// DayOf 返回某个时刻算哪一天。end 为 26 时，凌晨 2 点之前的都算前一天。
func DayOf(t time.Time, end int, loc *time.Location) time.Time {
	t = t.In(loc)
	y, m, d := t.Date()
	if t.Hour() < end-24 {
		d--
	}
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// Landed 表示这一集已经更新：下好了、正在下，或者下载出错。
func (x *Ep) Landed() bool {
	return x.State == EpDownloading || x.State == EpDone || x.State == EpError
}

// Days 把在追的番按最近一次更新的日期排好，新的在前。每部番只出现一次，没有更新的日子不列。
// fresh 为 true 时只算没看过的集，并把这部番没看的集数都写在一行里。
func (e *Engine) Days(fresh bool) []Day {
	c, now := e.cfg.Get(), e.now()
	loc := c.Zone()
	today := DayOf(now, c.DayEnd, loc)
	// 北京早上 6 点时西班牙才 23 点，等当地也过了零点再翻到新的一天。
	y, m, dd := now.Date()
	if here := time.Date(y, m, dd, 0, 0, 0, 0, loc); here.Before(today) {
		today = here
	}
	when := func(x *Ep) (ago int, at time.Time) {
		if at = x.Born; at.IsZero() {
			at = born(x.Published, x.Added)
		}
		// 还没翻页时出的，先放在今天。
		return max(0, int(math.Round(today.Sub(DayOf(at, c.DayEnd, loc)).Hours()/24))), at.In(loc)
	}
	rank := map[string]int{"ready": 0, "sub": 1, "down": 2, "error": 3}
	days := map[int]*Day{}
	e.db.view(func(s *State) {
		for id, sh := range s.Shows {
			var got []*Ep
			for _, x := range sh.Sorted() {
				if x.Landed() && !(fresh && x.Seen) {
					got = append(got, x)
				}
			}
			if len(got) == 0 {
				continue
			}
			// 以最新的一集为准；同一天到的其他集数并在一起。
			ago, _ := when(got[len(got)-1])
			r := DayRow{Show: id, Name: sh.Name, Image: sh.Subject.Image, State: "ready", Progress: 1, Seen: true}
			var n []float64
			for _, x := range got {
				d, at := when(x)
				if fresh || d == ago {
					n = append(n, x.N)
				}
				if d != ago {
					continue
				}
				r.Seen = r.Seen && x.Seen
				if at.After(r.At) {
					r.At, r.Clock = at, at.Format("15:04")
				}
				state := "ready"
				switch {
				case x.State == EpDownloading && x.Old == nil:
					state = "down"
					r.Progress = min(r.Progress, x.Progress)
				case x.State == EpError:
					state = "error"
				case c.Subtitle.Enabled && (x.Sub.State == SubNone || x.Sub.State == SubWaiting || x.Sub.State == SubFailed):
					state = "sub"
				}
				if rank[state] > rank[r.State] {
					r.State, r.Note = state, x.Note
				}
			}
			r.Eps = EpRanges(n)
			if d := today.AddDate(0, 0, -ago); r.Clock != "" && r.At.Day() != d.Day() {
				r.Real = fmt.Sprintf("%d月%d日", r.At.Month(), r.At.Day())
			}
			if days[ago] == nil {
				d := today.AddDate(0, 0, -ago)
				title := fmt.Sprintf("%d月%d日 周%s", d.Month(), d.Day(), []string{"日", "一", "二", "三", "四", "五", "六"}[d.Weekday()])
				if d.Year() != today.Year() {
					title = fmt.Sprintf("%d年%s", d.Year(), title)
				}
				days[ago] = &Day{Date: d.Format("2006-01-02"), Ago: ago, Title: title}
			}
			days[ago].Rows = append(days[ago].Rows, r)
		}
	})
	out := []Day{}
	for _, d := range days {
		sort.Slice(d.Rows, func(a, b int) bool {
			if x, y := d.Rows[a], d.Rows[b]; !x.At.Equal(y.At) {
				return x.At.After(y.At)
			}
			return d.Rows[a].Name < d.Rows[b].Name
		})
		out = append(out, *d)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Ago < out[b].Ago })
	return out
}

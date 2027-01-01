package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// News 是一条“可以看了”的消息。连接端右下角的图标靠它弹通知，关机时错过的下次开机补上。
type News struct {
	ID   int64     `json:"id"` // 从 1 开始递增
	Time time.Time `json:"time"`
	Show string    `json:"show"`
	N    float64   `json:"n"`
}

const newsKeep = 100

// newsGather 是等一等的时间：几部番常常一起更新，并成一条通知。
var newsGather = 10 * time.Second

// tell 在一集可以看了的时候调用。同一集后来换了更好的版本，不再说一遍。
func (e *Engine) tell(sh *Show, n float64, note string) {
	told := false
	e.db.view(func(s *State) {
		told = slices.ContainsFunc(s.News, func(x News) bool { return x.Show == sh.ID && x.N == n })
		if x := s.Shows[sh.ID]; x != nil && x.Eps[EpKey(n)] != nil {
			told = told || x.Eps[EpKey(n)].Seen // 字幕配好之前就看过了
		}
	})
	if told {
		return
	}
	e.notify(sh.Name, " 第 "+EpLabel(n)+" 集可以看了"+note)
	e.save(func(s *State) {
		s.News = append(s.News, News{ID: s.lastNews() + 1, Time: e.now(), Show: sh.ID, N: n})
		if n := len(s.News); n > newsKeep {
			s.News = append([]News(nil), s.News[n-newsKeep:]...)
		}
	})
}

func (s *State) lastNews() int64 {
	if len(s.News) == 0 {
		return 0
	}
	return s.News[len(s.News)-1].ID
}

// NewsText 是编号在某条之后的消息，已经写成一条通知。Title 为空表示没有新的。
type NewsText struct {
	Last  int64  `json:"last"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// WaitNews 等到 after 之后有新消息，或者等满 wait。after 为负，或者比最新的还大（主端的数据重建过）时，只告诉对方最新的编号。
func (e *Engine) WaitNews(ctx context.Context, after int64, wait time.Duration) NewsText {
	ch, stop := e.Subscribe()
	defer stop()
	end := time.After(wait)
	waited := false
	for {
		r := e.newsAfter(after)
		if r.Last != after {
			if waited && r.Last > after {
				select {
				case <-ctx.Done():
				case <-time.After(newsGather):
				}
				r = e.newsAfter(after)
			}
			return r
		}
		waited = true
		select {
		case <-ctx.Done():
			return r
		case <-end:
			return r
		case <-ch:
		}
	}
}

func (e *Engine) newsAfter(after int64) (r NewsText) {
	type row struct {
		name string
		eps  []float64
	}
	var rows []*row
	e.db.view(func(s *State) {
		r.Last = s.lastNews()
		if after < 0 {
			return
		}
		at := map[string]*row{}
		for i := len(s.News) - 1; i >= 0 && s.News[i].ID > after; i-- {
			x := s.News[i]
			sh := s.Shows[x.Show]
			if sh == nil {
				continue // 已经不追了
			}
			if at[x.Show] == nil {
				at[x.Show] = &row{name: sh.Name}
				rows = append(rows, at[x.Show])
			}
			at[x.Show].eps = append(at[x.Show].eps, x.N)
		}
	})
	switch len(rows) {
	case 0:
	case 1:
		r.Title, r.Text = cut(rows[0].name, 60), "第 "+EpRanges(rows[0].eps)+" 集可以看了"
	default:
		r.Title = fmt.Sprintf("%d 部番有新集可以看了", len(rows))
		// 通知里最多显示四行。
		show := rows
		if len(rows) > 4 {
			show = rows[:3]
		}
		var l []string
		for _, x := range show {
			l = append(l, cut(x.name, 24)+" 第 "+EpRanges(x.eps)+" 集")
		}
		if n := len(rows) - len(show); n > 0 {
			l = append(l, fmt.Sprintf("还有 %d 部", n))
		}
		r.Text = strings.Join(l, "\n")
	}
	return
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

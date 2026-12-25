// Package bangumi 查询 Bangumi 番组计划的条目信息。
package bangumi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// base 是接口地址，测试时会换成本地服务。
var base = "https://api.bgm.tv"

// SetBase 更换接口地址。
func SetBase(u string) { base = u }

// Subject 是一部番。
type Subject struct {
	ID       int       `json:"id"`
	Name     string    `json:"name"`   // 原名
	NameCN   string    `json:"nameCn"` // 中文名
	Aliases  []string  `json:"aliases"`
	Date     string    `json:"date"` // 开播日期 2026-10-01
	Total    int       `json:"total"`
	Platform string    `json:"platform"`
	Image    string    `json:"image"`
	Summary  string    `json:"summary"`
	Score    float64   `json:"score"`
	Episodes []Episode `json:"episodes"`
}

// Episode 是一集正片。Sort 是连续编号（第二季可能从 13 开始），Ep 是本季第几集。
type Episode struct {
	Ep      float64 `json:"ep"`
	Sort    float64 `json:"sort"`
	NameCN  string  `json:"nameCn"`
	AirDate string  `json:"airDate"`
}

// Title 优先返回中文名。
func (s Subject) Title() string {
	if s.NameCN != "" {
		return s.NameCN
	}
	return s.Name
}

// Start 是开播日期，未知时为零值。
func (s Subject) Start() time.Time {
	t, _ := time.ParseInLocation("2006-01-02", s.Date, time.FixedZone("CST", 8*3600))
	return t
}

type raw struct {
	ID       int    `json:"id"`
	Type     int    `json:"type"`
	Name     string `json:"name"`
	NameCN   string `json:"name_cn"`
	Date     string `json:"date"`
	Platform string `json:"platform"`
	Summary  string `json:"summary"`
	Eps      int    `json:"eps"`
	Total    int    `json:"total_episodes"`
	Images   struct {
		Large  string `json:"large"`
		Common string `json:"common"`
	} `json:"images"`
	Rating struct {
		Score float64 `json:"score"`
	} `json:"rating"`
	Infobox []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	} `json:"infobox"`
}

func (r raw) subject() Subject {
	s := Subject{ID: r.ID, Name: r.Name, NameCN: r.NameCN, Date: r.Date, Total: r.Eps, Platform: r.Platform,
		Image: r.Images.Large, Summary: r.Summary, Score: r.Rating.Score}
	if s.Total == 0 {
		s.Total = r.Total
	}
	if s.Image == "" {
		s.Image = r.Images.Common
	}
	for _, kv := range r.Infobox {
		if kv.Key != "别名" {
			continue
		}
		var one string
		var many []struct {
			V string `json:"v"`
		}
		if json.Unmarshal(kv.Value, &one) == nil {
			s.Aliases = append(s.Aliases, one)
		} else if json.Unmarshal(kv.Value, &many) == nil {
			for _, m := range many {
				s.Aliases = append(s.Aliases, m.V)
			}
		}
	}
	return s
}

// Search 按名字搜索动画，最像的排前面。
func Search(ctx context.Context, name string) ([]Subject, error) {
	var r struct {
		Data []raw `json:"data"`
	}
	body := map[string]any{"keyword": name, "sort": "match", "filter": map[string]any{"type": []int{2}}}
	if err := netx.PostJSON(ctx, base+"/v0/search/subjects?limit=20", nil, body, &r); err != nil {
		return nil, err
	}
	var out []Subject
	for _, x := range r.Data {
		out = append(out, x.subject())
	}
	Rank(out, name, time.Now())
	return out, nil
}

// Rank 按名字相似度排序，同样相似时近期开播的优先。
func Rank(list []Subject, name string, now time.Time) {
	k := zh.Key(name)
	score := func(s Subject) int {
		best := 0
		for _, n := range append([]string{s.NameCN, s.Name}, s.Aliases...) {
			x := zh.Key(n)
			switch {
			case x == "":
			case x == k:
				best = max(best, 100)
			case strings.HasPrefix(x, k), strings.HasPrefix(k, x):
				best = max(best, 60)
			case strings.Contains(x, k), strings.Contains(k, x):
				best = max(best, 45)
			}
		}
		if d := s.Start(); !d.IsZero() {
			if age := now.Sub(d); age < 200*24*time.Hour {
				best += 20
			}
		}
		return best
	}
	sort.SliceStable(list, func(a, b int) bool { return score(list[a]) > score(list[b]) })
}

// Get 读取条目详情和正片分集。
func Get(ctx context.Context, id int) (Subject, error) {
	var r raw
	if err := netx.GetJSON(ctx, fmt.Sprintf("%s/v0/subjects/%d", base, id), &r); err != nil {
		return Subject{}, err
	}
	s := r.subject()
	for off := 0; off < 2000; off += 100 {
		var e struct {
			Total int `json:"total"`
			Data  []struct {
				Ep      float64 `json:"ep"`
				Sort    float64 `json:"sort"`
				NameCN  string  `json:"name_cn"`
				Name    string  `json:"name"`
				AirDate string  `json:"airdate"`
			} `json:"data"`
		}
		q := url.Values{"subject_id": {fmt.Sprint(id)}, "type": {"0"}, "limit": {"100"}, "offset": {fmt.Sprint(off)}}
		if err := netx.GetJSON(ctx, base+"/v0/episodes?"+q.Encode(), &e); err != nil {
			return s, err
		}
		for _, x := range e.Data {
			n := x.NameCN
			if n == "" {
				n = x.Name
			}
			if x.Ep == 0 {
				x.Ep = x.Sort
			}
			s.Episodes = append(s.Episodes, Episode{Ep: x.Ep, Sort: x.Sort, NameCN: n, AirDate: x.AirDate})
		}
		if len(e.Data) < 100 {
			break
		}
	}
	return s, nil
}

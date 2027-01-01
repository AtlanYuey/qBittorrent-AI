package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

type siteRow struct {
	Name   string `json:"name"`
	Home   string `json:"home"`
	URL    string `json:"url"`
	On     bool   `json:"on"`
	Custom bool   `json:"custom"`
	Search bool   `json:"search"` // 能按番名搜索
	Text   string `json:"text"`   // 近况
	Bad    bool   `json:"bad"`
}

// sites 列出所有资源站和它们的近况。
func (s *Server) sites() []siteRow {
	c := s.cfg.Get()
	st := s.eng.Hub.Status()
	var out []siteRow
	for _, x := range c.AllSites() {
		r := siteRow{Name: x.Name, Home: x.Home, URL: x.Latest, Custom: x.Custom, Search: x.Search != "", On: !slices.Contains(c.SitesOff, x.Name)}
		if x.Custom {
			for _, f := range c.Feeds {
				if f.Name == x.Name {
					r.URL = f.URL
				}
			}
		}
		at := func(t time.Time) string { return t.Local().Format("15:04") }
		switch v := st[x.Name]; {
		case !r.On:
			r.Text = "已关闭"
		case v.Err != "":
			r.Bad = true
			r.Text = v.Err
			if time.Until(v.Until) > 0 {
				r.Text += "，" + at(v.Until) + " 再试"
			}
		case !v.OK.IsZero():
			r.Text = "正常，" + at(v.OK) + " 读过"
			if v.Count > 0 {
				r.Text += fmt.Sprintf("，最新 %d 条", v.Count)
			}
		default:
			r.Text = "等下一轮读取"
		}
		out = append(out, r)
	}
	return out
}

func (s *Server) siteRoutes(api register) {
	api("GET /api/sites", false, func(http.ResponseWriter, *http.Request) (any, error) { return s.sites(), nil })
	// 添加一个资源站：先读一次，确认能用。
	api("POST /api/site/add", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ URL, Name string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.URL) == "" {
			return nil, bad("请填写网站或 RSS 的地址")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		x, l, err := source.Probe(ctx, in.URL)
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		if n := strings.TrimSpace(in.Name); n != "" {
			x.Name = n
		}
		u := x.Latest
		if x.Search != "" {
			u = x.Search
		}
		var dup error
		err = s.cfg.Update(func(c *config.Config) {
			used := map[string]bool{}
			for _, y := range c.AllSites() {
				used[y.Name] = true
				if y.Custom && (y.Latest == x.Latest || y.Search == u) {
					dup = bad("“%s”已经添加过了", y.Name)
				}
			}
			if dup != nil {
				return
			}
			base := x.Name
			for i := 2; used[x.Name]; i++ {
				x.Name = fmt.Sprintf("%s %d", base, i)
			}
			c.Feeds = append(c.Feeds, config.Feed{Name: x.Name, URL: u})
			c.SitesOff = slices.DeleteFunc(c.SitesOff, func(n string) bool { return n == x.Name })
		})
		if dup != nil {
			err = dup
		}
		if err != nil {
			return nil, err
		}
		s.eng.Log("info", "", "已添加资源站 %s，读到 %d 条", x.Name, len(l))
		s.eng.CheckNow("")
		return map[string]any{"name": x.Name, "count": len(l), "search": x.Search != ""}, nil
	})
	api("POST /api/site/remove", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Name string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		n := 0
		err := s.cfg.Update(func(c *config.Config) {
			n = len(c.Feeds)
			c.Feeds = slices.DeleteFunc(c.Feeds, func(f config.Feed) bool { return f.Name == in.Name })
			n -= len(c.Feeds)
			c.SitesOff = slices.DeleteFunc(c.SitesOff, func(x string) bool { return x == in.Name })
		})
		if err == nil && n == 0 {
			err = bad("只能删除自己添加的资源站，内置的可以关掉")
		}
		return map[string]bool{"ok": err == nil}, err
	})
}

// testSites 立刻把每个资源站都读一遍。
func (s *Server) testSites(ctx context.Context) any {
	res := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, x := range s.cfg.Get().Sites() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, newest, err := s.eng.Hub.Test(ctx, x)
			msg := fmt.Sprintf("正常，读到 %d 条", n)
			switch {
			case err != nil:
				msg = err.Error()
			case n == 0:
				msg = "能连上，但没有内容"
			case !newest.IsZero():
				msg += "，最新一条是 " + newest.Local().Format("1月2日 15:04")
			}
			mu.Lock()
			res[x.Name] = msg
			mu.Unlock()
		}()
	}
	wg.Wait()
	return map[string]any{"sites": res, "list": s.sites()}
}

// after 在设置改变后按需要重新检查：只有和选源有关的才重新判断，改了资源站才重新去读。
func (s *Server) after(old, c config.Config) {
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	switch {
	case js(old.SitesOff) != js(c.SitesOff) || js(old.Feeds) != js(c.Feeds) || old.Proxy != c.Proxy:
		s.eng.CheckNow("")
	case !reflect.DeepEqual(old.Order, c.Order) || js(old.Rippers) != js(c.Rippers) || js(old.Groups) != js(c.Groups) || js(old.Block) != js(c.Block) ||
		old.WaitHours != c.WaitHours || old.Upgrade != c.Upgrade || old.QB != c.QB || old.Root != c.Root || old.Subtitle.Enabled != c.Subtitle.Enabled || old.TG != c.TG:
		s.eng.Recheck("")
	}
}

// dayNote 说明最近更新按什么算一天。
func dayNote(c config.Config) string {
	zone := map[string]string{"cst": "北京时间", "jst": "日本时间", "local": "主端当地时间"}[c.DayZone]
	if zone == "" {
		zone = "北京时间"
	}
	if c.DayEnd == 24 {
		return zone + "，零点换日"
	}
	return fmt.Sprintf("%s，%s %d:00 前更新的列在前一天", zone, map[bool]string{true: "早上", false: "凌晨"}[c.DayEnd == 30], c.DayEnd-24)
}

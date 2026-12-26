package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/picker"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

const quietFor = 3 * time.Hour // 资源站连续这么久读不到，才提醒用户

// feeds 像 RSS 阅读器那样，定时把每个资源站的最新发布读一遍，看看有没有在追的番。
func (e *Engine) feeds(ctx context.Context) {
	c, now := e.cfg.Get(), e.now()
	every := time.Duration(max(c.PollMinutes, 5)) * time.Minute
	active := 0
	e.db.view(func(s *State) {
		for _, sh := range s.Shows {
			if sh.Paused {
				continue
			}
			active++
			if e.interval(sh, c, now) <= 10*time.Minute {
				every = 5 * time.Minute // 有番这两天该更新了
			}
		}
	})
	e.mu.Lock()
	due := now.Sub(e.fedAt) >= every
	if due && active > 0 {
		e.fedAt = now
	}
	e.mu.Unlock()
	if !due || active == 0 {
		return
	}
	sites := c.Sites()
	fresh := e.Latest(ctx, sites)
	e.noteSites(sites)
	if len(fresh) == 0 || ctx.Err() != nil {
		return
	}
	var hit []string
	for _, sh := range e.Shows() {
		if !sh.Paused && slices.ContainsFunc(fresh, matcher(sh).OK) {
			hit = append(hit, sh.ID)
		}
	}
	if len(hit) == 0 {
		return
	}
	e.save(func(s *State) {
		for _, id := range hit {
			if sh := s.Shows[id]; sh != nil {
				sh.NextCheck = time.Time{}
			}
		}
	})
	e.poke()
}

// searchAge 决定多久到各站重新搜一遍。平时有新发布靠 feeds 就能发现，搜索只是查漏补缺。
func (e *Engine) searchAge(sh *Show) time.Duration {
	e.mu.Lock()
	force := e.force[sh.ID]
	delete(e.force, sh.ID)
	e.mu.Unlock()
	switch {
	case force:
		return time.Minute
	case sh.Finished:
		return 20 * time.Hour
	case sh.Primary == nil:
		return time.Hour
	}
	return 6 * time.Hour
}

// noteSites 在某个站连续很久读不到时提醒一次，恢复后再说一声。偶尔一次失败只在设置页里显示。
func (e *Engine) noteSites(sites []source.Site) {
	st := e.Hub.Status()
	type ev struct{ level, text string }
	var out []ev
	e.mu.Lock()
	on := map[string]bool{}
	for _, s := range sites {
		on[s.Name] = true
		x := st[s.Name]
		switch {
		case x.Err != "" && time.Since(x.Since) >= quietFor && e.siteErr[s.Name] == "":
			e.siteErr[s.Name] = x.Err
			out = append(out, ev{"warn", fmt.Sprintf("%s 已经 %d 小时读不到（%s），其他资源站照常检查", s.Name, int(time.Since(x.Since).Hours()), x.Err)})
		case x.Err == "" && e.siteErr[s.Name] != "":
			delete(e.siteErr, s.Name)
			out = append(out, ev{"info", s.Name + " 已恢复"})
		}
	}
	for k := range e.siteErr {
		if !on[k] {
			delete(e.siteErr, k)
		}
	}
	e.mu.Unlock()
	for _, x := range out {
		e.Log(x.level, "", "%s", x.text)
	}
}

func sitesOf(t *picker.Track) []string {
	var l []string
	for _, it := range t.Eps {
		for _, s := range it.Sites {
			if !slices.Contains(l, s) {
				l = append(l, s)
			}
		}
	}
	slices.Sort(l)
	return l
}

// learnRippers 记下新见到的搬运组。它们彼此同级，由程序按字幕和画质挑，用户可以再排进名单。用户删掉过的不再加。
func (e *Engine) learnRippers(sh *Show, res picker.Result, c config.Config) {
	var seen []string
	e.db.view(func(s *State) { seen = slices.Clone(s.Rippers) })
	for _, t := range res.Tracks {
		g := strings.TrimSpace(t.Group)
		switch zh.Key(g) {
		case "", "未署名", "转载", "搬运", "搬运组", "raw", "raws", "webdl":
			continue
		}
		if !picker.Platform(t.Source) || slices.ContainsFunc(seen, func(x string) bool { return zh.Key(x) == zh.Key(g) }) ||
			picker.InGroups(c.Rippers, g) || picker.InGroups(c.RippersNew, g) || picker.InGroups(c.Groups, g) || picker.InGroups(c.Block, g) {
			continue
		}
		seen = append(seen, g)
		if err := e.cfg.Update(func(c *config.Config) { c.RippersNew = append(c.RippersNew, g) }); err != nil {
			continue
		}
		e.save(func(s *State) { s.Rippers = append(s.Rippers, g) })
		e.Log("info", sh.Name, "发现新的搬运组 %s（%s），已加入搬运组，可以在“设置 → 来源”里排顺序", g, t.Source)
	}
}

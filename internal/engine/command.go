package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// Intent 是对一句话的理解。
type Intent struct {
	Action string `json:"action"` // add、find、status、switch、pause、resume、check、subtitle、remove
	Want
	Source string `json:"source"` // 只在 switch 时有
}

var (
	reQuote   = regexp.MustCompile(`[《「『“"]([^》」』”"]+)[》」』”"]`)
	rePolite  = regexp.MustCompile(`^(请|麻烦|帮我|帮忙|给我|我想要|我想|我要|我准备|想要|想|要|开始|自动|把|一下|\s)+`)
	reAddVerb = regexp.MustCompile(`^(追番|追剧|追一下|追|看|下载|订阅|添加|加入|加)\s*`)
	reTailW   = regexp.MustCompile(`(\s|这部番|这部动画|这部|动画|新番|吧|呀|啊|谢谢|。|！|!|，|,)+$`)
	reSource  = regexp.MustCompile(`(?i)(换成|改成|换到|改用|用)\s*([^\s，。]+(?:\s[A-Za-z0-9\-]+)*)`)
)

// parseRule 在没有 AI 时按固定说法理解指令。看不懂时动作为空。
func parseRule(text string) Intent {
	t := strings.TrimSpace(text)
	title := ""
	if m := reQuote.FindStringSubmatch(t); m != nil {
		title = strings.TrimSpace(m[1])
	}
	has := func(w ...string) bool {
		return slices.ContainsFunc(w, func(x string) bool { return strings.Contains(t, x) })
	}
	strip := func(w ...string) string {
		if title != "" {
			return title
		}
		s := t
		for _, x := range w {
			s = strings.ReplaceAll(s, x, "")
		}
		return reTailW.ReplaceAllString(rePolite.ReplaceAllString(strings.TrimSpace(s), ""), "")
	}
	switch {
	case has("删除", "移除", "删掉") && !has("字幕"):
		return Intent{Action: "remove", Want: Want{Title: strip("删除", "移除", "删掉")}}
	case has("暂停", "别追", "不追", "停止追"):
		return Intent{Action: "pause", Want: Want{Title: strip("暂停", "停止追", "别追了", "别追", "不追了", "不追")}}
	case has("继续追", "恢复追", "继续下载"):
		return Intent{Action: "resume", Want: Want{Title: strip("继续追", "恢复追", "继续下载")}}
	case has("检查更新", "检查一下", "刷新"):
		return Intent{Action: "check", Want: Want{Title: title}}
	case has("字幕") && has("重新", "再找", "换一个"):
		return Intent{Action: "subtitle", Want: Want{Title: title}}
	case has("进度", "更新到", "到第几集", "状态", "怎么样了"):
		return Intent{Action: "status", Want: Want{Title: title}}
	}
	if m := regexp.MustCompile(`字幕\s*(?:换成|改成|改用|用|选)\s*([^\s，。的]+)`).FindStringSubmatch(t); m != nil && title != "" {
		return Intent{Action: "sub", Want: Want{Title: title}, Source: m[1]}
	}
	if m := reSource.FindStringSubmatch(t); m != nil && title != "" && !reAddVerb.MatchString(rePolite.ReplaceAllString(t, "")) {
		return Intent{Action: "switch", Want: Want{Title: title}, Source: m[2]}
	}
	if title == "" {
		title = reTailW.ReplaceAllString(strings.TrimSpace(reAddVerb.ReplaceAllString(rePolite.ReplaceAllString(t, ""), "")), "")
	}
	return Intent{Action: "add", Want: Want{Title: title}}
}

func (e *Engine) findShow(title string) *Show {
	k := zh.Key(title)
	if k == "" {
		return nil
	}
	var best *Show
	e.db.view(func(s *State) {
		for _, sh := range s.Shows {
			for _, n := range append([]string{sh.Name, sh.Subject.NameCN, sh.Subject.Name}, sh.Subject.Aliases...) {
				x := zh.Key(n)
				if x == k || (len([]rune(k)) >= 3 && strings.Contains(x, k)) {
					best = clone(sh)
				}
			}
		}
	})
	return best
}

func (e *Engine) summary(sh *Show) string {
	done, last := 0, 0.0
	for _, x := range sh.Eps {
		if x.State == EpDone {
			done++
			last = max(last, x.N)
		}
	}
	s := fmt.Sprintf("《%s》已下好 %d 集", sh.Name, done)
	if last > 0 {
		s += "，最新第 " + EpLabel(last) + " 集"
	}
	if sh.Primary != nil {
		s += "，来源 " + sh.Primary.String()
	}
	if sh.Paused {
		s += "，已暂停"
	} else if sh.Finished {
		s += "，已完结"
	} else if sh.Note != "" {
		s += "。" + sh.Note
	}
	return s
}

// act 执行一个针对在追番剧的动作，返回要告诉用户的结果。
func (e *Engine) act(in Intent) string {
	sh := e.findShow(in.Title)
	if in.Title != "" && sh == nil {
		return "在追的番里没有《" + in.Title + "》"
	}
	switch in.Action {
	case "status":
		if sh != nil {
			return e.summary(sh)
		}
		var l []string
		for _, s := range e.Shows() {
			l = append(l, e.summary(s))
		}
		if len(l) == 0 {
			return "还没有在追的番"
		}
		return strings.Join(l, "\n")
	case "check":
		if sh != nil {
			e.CheckNow(sh.ID)
			return "正在检查《" + sh.Name + "》"
		}
		e.CheckNow("")
		return "正在检查所有番的更新"
	}
	if sh == nil {
		return "请说清楚是哪一部番"
	}
	switch in.Action {
	case "pause":
		e.Pause(sh.ID, true)
		return "已暂停《" + sh.Name + "》，下载好的文件不受影响"
	case "resume":
		e.Pause(sh.ID, false)
		return "继续追《" + sh.Name + "》"
	case "subtitle":
		n := 0
		e.edit(sh.ID, func(s *Show) {
			for _, x := range s.Eps {
				if x.State == EpDone && (x.Sub.State == SubWaiting || x.Sub.State == SubFailed) {
					x.Sub.State, x.Sub.Tries, x.Sub.Next = SubNone, 0, time.Time{}
					n++
				}
			}
		})
		if n == 0 {
			return "《" + sh.Name + "》没有缺字幕的集。想换某一集的字幕，请在详情里点“换一个字幕”"
		}
		return fmt.Sprintf("正在给《%s》的 %d 集重新找字幕", sh.Name, n)
	case "sub":
		k := zh.Key(in.Source)
		if k == "" || k == "自动" {
			_ = e.PickSub(sh.ID, -1, "")
			return "《" + sh.Name + "》的字幕已恢复自动选择"
		}
		want, _ := tg.Platform(in.Source)
		for _, x := range sh.Subs {
			if p := strings.Split(x.Key, "|"); len(p) == 3 && p[1] == want || strings.Contains(zh.Key(x.Platform), k) {
				if err := e.PickSub(sh.ID, -1, x.Key); err != nil {
					return err.Error()
				}
				return fmt.Sprintf("《%s》的字幕改用 %s，已下好的集会马上换，之后的每一集也用它", sh.Name, x.Platform)
			}
		}
		return "《" + sh.Name + "》目前没有找到“" + in.Source + "”的字幕。可以在详情里查看能用的字幕来源"
	case "switch":
		k := zh.Key(in.Source)
		for _, t := range sh.Tracks {
			if k != "" && (strings.Contains(zh.Key(t.Group), k) || zh.Key(t.Source) == k || strings.Contains(k, zh.Key(t.Group)) && zh.Key(t.Group) != "") {
				if err := e.Switch(sh.ID, t.Key); err != nil {
					return err.Error()
				}
				return fmt.Sprintf("《%s》之后改从 %s 下载，已下载的集不变", sh.Name, t.Group+" "+t.Source)
			}
		}
		return "《" + sh.Name + "》目前没有“" + in.Source + "”的资源"
	}
	return ""
}

// sureAbout 判断搜索结果是否明确：名字完全一致，且没有第二个同名条目。
func sureAbout(list []bangumi.Subject, name string, now time.Time) bool {
	k := zh.Key(name)
	// 说的是老番，但后面还有续作（第二季、剧场版……）：先问清楚是哪一部。
	if d := list[0].Start(); !d.IsZero() && now.Sub(d) > 200*24*time.Hour {
		for _, s := range list[1:] {
			if x := zh.Key(s.NameCN); x != k && strings.HasPrefix(x, k) && s.Start().After(d) {
				return false
			}
		}
	}
	same := 0
	for i, s := range list {
		for _, n := range append([]string{s.NameCN, s.Name}, s.Aliases...) {
			if zh.Key(n) == k {
				same++
				if i > 0 && same == 1 {
					return false
				}
				break
			}
		}
	}
	return same == 1
}

// ---- 给界面的查询 ----

// Shows 返回所有番，更新中的排前面，再按最近有动静的时间排序。
func (e *Engine) Shows() []*Show {
	var l []*Show
	e.db.view(func(s *State) {
		for _, sh := range s.Shows {
			l = append(l, clone(sh))
		}
	})
	key := func(s *Show) time.Time {
		t := s.Added
		for _, x := range s.Eps {
			if x.DoneAt.After(t) {
				t = x.DoneAt
			}
		}
		return t
	}
	slices.SortFunc(l, func(a, b *Show) int {
		if x, y := a.Paused || a.Finished, b.Paused || b.Finished; x != y {
			if x {
				return 1
			}
			return -1
		}
		if c := key(b).Compare(key(a)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return l
}

// Show 返回一部番。
func (e *Engine) Show(id string) *Show { return e.show(id) }

// Live 是一个任务的实时状态。
type Live struct {
	Progress float64 `json:"progress"`
	Speed    int64   `json:"speed"`
	Up       int64   `json:"up"`
	Ratio    float64 `json:"ratio"`
	ETA      int64   `json:"eta"`
	Seeds    int     `json:"seeds"`
	State    string  `json:"state"`
	Size     int64   `json:"size"`
}

// LiveOf 返回任务的实时状态。
func (e *Engine) LiveOf(hash string) (Live, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.live[hash]
	return Live{t.Progress, t.DLSpeed, t.UPSpeed, t.Ratio, t.ETA, t.Seeds, t.State, t.Size}, ok
}

// Health 是各部分的连接状态。
type Health struct {
	QB      string            `json:"qb"` // 版本号
	QBError string            `json:"qbError"`
	Sites   map[string]string `json:"sites"` // 站点 → 错误
}

// Health 返回连接状态。
func (e *Engine) Health() Health {
	e.mu.Lock()
	defer e.mu.Unlock()
	h := Health{QB: e.qbVer, QBError: e.qbErr, Sites: map[string]string{}}
	for k, v := range e.siteErr {
		h.Sites[k] = v
	}
	return h
}

// Events 返回最近的日志，新的在前。
func (e *Engine) Events(limit int) []Event {
	var out []Event
	e.db.view(func(s *State) {
		for i := len(s.Events) - 1; i >= 0 && len(out) < limit; i-- {
			out = append(out, s.Events[i])
		}
	})
	return out
}

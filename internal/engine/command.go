package engine

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/llm"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// Reply 是对一句话的回应。Choices 不为空时需要用户点选是哪一部。
type Reply struct {
	Text    string            `json:"text"`
	Typed   string            `json:"typed"`
	Choices []bangumi.Subject `json:"choices"`
	Added   string            `json:"added"` // 新加入的番
}

var (
	reQuote   = regexp.MustCompile(`[《「『“"]([^》」』”"]+)[》」』”"]`)
	rePolite  = regexp.MustCompile(`^(请|麻烦|帮我|帮忙|给我|我想要|我想|我要|我准备|想要|想|要|开始|自动|把|一下|\s)+`)
	reAddVerb = regexp.MustCompile(`^(追番|追剧|追一下|追|看|下载|订阅|添加|加入|加)\s*`)
	reTailW   = regexp.MustCompile(`(\s|这部番|这部动画|这部|动画|新番|吧|呀|啊|谢谢|。|！|!|，|,)+$`)
	reSource  = regexp.MustCompile(`(?i)(换成|改成|换到|改用|用)\s*([^\s，。]+(?:\s[A-Za-z0-9\-]+)*)`)
)

// parseRule 在没有 AI 时按固定说法理解指令。
func parseRule(text string) llm.Intent {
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
	case has("暂停", "别追", "不追", "停止追"):
		return llm.Intent{Action: "pause", Title: strip("暂停", "停止追", "别追了", "别追", "不追了", "不追")}
	case has("继续追", "恢复追", "继续下载"):
		return llm.Intent{Action: "resume", Title: strip("继续追", "恢复追", "继续下载")}
	case has("检查更新", "检查一下", "刷新"):
		return llm.Intent{Action: "check", Title: title}
	case has("字幕") && has("重新", "再找", "换一个"):
		return llm.Intent{Action: "subtitle", Title: title}
	case has("进度", "更新到", "到第几集", "状态", "怎么样了"):
		return llm.Intent{Action: "status", Title: title}
	}
	if m := reSource.FindStringSubmatch(t); m != nil && title != "" && !reAddVerb.MatchString(rePolite.ReplaceAllString(t, "")) {
		return llm.Intent{Action: "switch", Title: title, Source: m[2]}
	}
	if title == "" {
		title = reTailW.ReplaceAllString(strings.TrimSpace(reAddVerb.ReplaceAllString(rePolite.ReplaceAllString(t, ""), "")), "")
	}
	return llm.Intent{Action: "add", Title: title}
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

// Command 处理用户的一句话。
func (e *Engine) Command(ctx context.Context, text string) (Reply, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Reply{Text: "请告诉我想追哪部番，例如：我要追《FX 战士久留美》"}, nil
	}
	in := parseRule(text)
	ai := e.LLM()
	if ai.Enabled() {
		var names []string
		e.db.view(func(s *State) {
			for _, sh := range s.Shows {
				names = append(names, sh.Name)
			}
		})
		slices.Sort(names)
		x, err := ai.Understand(ctx, text, names)
		if err != nil {
			e.Log("warn", "", "AI 暂时不可用，按固定说法理解：%v", err)
		} else {
			// 书名号里的名字以用户写的为准。
			if m := reQuote.FindStringSubmatch(text); m != nil && x.Action == "add" {
				x.Title = strings.TrimSpace(m[1])
			}
			in = x
		}
	}
	if in.Action == "other" {
		if in.Reply == "" {
			in.Reply = "我没听懂。可以这样说：我要追《番名》"
		}
		return Reply{Text: in.Reply}, nil
	}
	sh := e.findShow(in.Title)
	if in.Action != "add" && in.Title != "" && sh == nil {
		return Reply{Text: "在追的番里没有《" + in.Title + "》"}, nil
	}
	switch in.Action {
	case "status":
		if sh != nil {
			return Reply{Text: e.summary(sh)}, nil
		}
		var l []string
		for _, s := range e.Shows() {
			l = append(l, e.summary(s))
		}
		if len(l) == 0 {
			return Reply{Text: "还没有在追的番"}, nil
		}
		return Reply{Text: strings.Join(l, "\n")}, nil
	case "check":
		if sh != nil {
			e.CheckNow(sh.ID)
			return Reply{Text: "正在检查《" + sh.Name + "》"}, nil
		}
		e.CheckNow("")
		return Reply{Text: "正在检查所有番的更新"}, nil
	case "pause", "resume", "switch", "subtitle":
		if sh == nil {
			return Reply{Text: "请说清楚是哪一部番"}, nil
		}
	}
	switch in.Action {
	case "pause":
		e.Pause(sh.ID, true)
		return Reply{Text: "已暂停《" + sh.Name + "》，下载好的文件不受影响"}, nil
	case "resume":
		e.Pause(sh.ID, false)
		return Reply{Text: "继续追《" + sh.Name + "》"}, nil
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
			return Reply{Text: "《" + sh.Name + "》没有缺字幕的集。想换某一集的字幕，请在详情里点“换一个字幕”"}, nil
		}
		return Reply{Text: fmt.Sprintf("正在给《%s》的 %d 集重新找字幕", sh.Name, n)}, nil
	case "switch":
		k := zh.Key(in.Source)
		for _, t := range sh.Tracks {
			if k != "" && (strings.Contains(zh.Key(t.Group), k) || zh.Key(t.Source) == k || strings.Contains(k, zh.Key(t.Group)) && zh.Key(t.Group) != "") {
				if err := e.Switch(sh.ID, t.Key); err != nil {
					return Reply{}, err
				}
				return Reply{Text: fmt.Sprintf("《%s》之后改从 %s 下载，已下载的集不变", sh.Name, t.Group+" "+t.Source)}, nil
			}
		}
		return Reply{Text: "《" + sh.Name + "》目前没有“" + in.Source + "”的资源"}, nil
	}

	if in.Title == "" {
		return Reply{Text: "请告诉我番名，例如：我要追《FX 战士久留美》"}, nil
	}
	if sh != nil && zh.Key(sh.Name) == zh.Key(in.Title) {
		return Reply{Text: "已经在追了。" + e.summary(sh)}, nil
	}
	list, err := bangumi.Search(ctx, in.Title)
	if err != nil {
		return Reply{}, fmt.Errorf("查找番剧信息失败：%w", err)
	}
	if len(list) == 0 && ai.Enabled() {
		names, _ := ai.Names(ctx, in.Title)
		for _, n := range names {
			if l, err := bangumi.Search(ctx, n); err == nil && len(l) > 0 {
				list = l
				break
			}
		}
	}
	if len(list) == 0 {
		return Reply{Text: "没有找到《" + in.Title + "》，换个写法试试（中文名、日文原名都可以）"}, nil
	}
	if sure(list, in.Title, e.now()) {
		s, err := e.Add(ctx, list[0].ID, in.Title, 0)
		if err != nil {
			return Reply{}, err
		}
		return Reply{Text: "开始追《" + s.Name + "》，正在查找资源", Added: s.ID}, nil
	}
	return Reply{Text: "找到几部相近的，请选一部：", Typed: in.Title, Choices: list[:min(len(list), 6)]}, nil
}

// sure 判断搜索结果是否明确：名字完全一致，且没有第二个同名条目。
func sure(list []bangumi.Subject, name string, now time.Time) bool {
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

package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/ass"
	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/mkv"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

func (e *Engine) subtitlesDue(ctx context.Context) {
	now := e.now()
	type job struct {
		id string
		n  float64
	}
	var jobs []job
	ready := e.tg != nil && e.tg.Ready()
	e.db.view(func(s *State) {
		for id, sh := range s.Shows {
			if sh.Paused {
				continue
			}
			for _, x := range sh.Sorted() {
				if x.State != EpDone {
					continue
				}
				due := ready && !now.Before(x.Sub.Next)
				if x.Sub.State == SubNone || x.Sub.Redo || x.Sub.State == SubWaiting && due || x.Sub.Temp != "" && due {
					jobs = append(jobs, job{id, x.N})
				}
			}
		}
	})
	for _, j := range jobs {
		if ctx.Err() != nil {
			return
		}
		func() {
			defer e.lock(j.id)()
			e.subtitle(ctx, j.id, j.n, false)
		}()
	}
	e.scanDue(ctx)
}

func subPath(video, suffix string) string {
	return strings.TrimSuffix(video, filepath.Ext(video)) + suffix + ".ass"
}

// subtitle 给一集配字幕。调用者持有这部番的锁。
func (e *Engine) subtitle(ctx context.Context, id string, n float64, first bool) {
	sh := e.show(id)
	if sh == nil {
		return
	}
	x := sh.Eps[EpKey(n)]
	if x == nil || x.State != EpDone {
		return
	}
	c := e.cfg.Get()
	set := func(s Sub, note string) {
		s.Skip = x.Sub.Skip
		again := x.Sub.State != SubNone && x.Sub.State != SubWaiting
		e.editEp(id, n, func(x *Ep) { x.Sub = s })
		if note != "" {
			e.Log("good", sh.Name, "第 %s 集%s", EpLabel(n), note)
			if !again && e.now().Sub(x.Published) < 72*time.Hour { // 补旧集时不逐集打扰
				e.notify(sh.Name, " 第 "+EpLabel(n)+" 集可以看了"+note)
			}
		}
	}
	if !c.Subtitle.Enabled {
		set(Sub{State: SubOff}, "")
		return
	}
	if !exists(x.Video) {
		set(Sub{State: SubFailed, Detail: "视频文件不在了"}, "")
		return
	}
	var tracks []parsed
	if strings.EqualFold(filepath.Ext(x.Video), ".mkv") {
		l, err := mkv.Subtitles(x.Video)
		if err != nil {
			e.Log("warn", sh.Name, "第 %s 集读取内封字幕失败：%v", EpLabel(n), err)
		}
		tracks = parseTracks(l)
	}
	e.noteInside(id, n, tracks)
	chs, cht, ref := choose(tracks)

	pick := x.SubPick
	if pick == "" {
		pick = sh.SubPick
	}
	if pick == "auto" {
		pick = ""
	}
	temp := ""
	var r *found
	why := ""
	if pick != "" {
		if r, why = e.fromPick(ctx, sh, x, pick, chs, cht, ref); r == nil {
			temp = why
			if e.now().Sub(x.DoneAt) > 14*24*time.Hour && x.Sub.Tries > 6 {
				temp = "" // 等了很久还是没有，就用自动选的
			}
			// 已经有字幕顶着：不用换，过一阵再看指定的来源出了没有。
			if x.Sub.File != "" && exists(x.Sub.File) || x.Sub.State == SubHard {
				now, tries := e.now(), x.Sub.Tries+1
				e.editEp(id, n, func(x *Ep) {
					x.Sub.Redo, x.Sub.Temp, x.Sub.Tries, x.Sub.Next = false, temp, tries, now.Add(subWait(tries))
				})
				return
			}
		}
	}
	if r == nil {
		r, why = e.auto(ctx, sh, x, chs, cht, ref, c, first)
	}
	if r == nil {
		if temp != "" {
			why = temp
		}
		e.retrySub(id, x, why)
		return
	}
	s := Sub{State: r.state, Key: r.key, From: r.name, Shift: r.shift, Checked: r.checked, Detail: r.detail, Temp: temp}
	note := "，" + r.detail
	if r.f != nil {
		if err := e.write(x.Video, r.f, c); err != nil {
			e.retrySub(id, x, "写字幕失败："+err.Error())
			return
		}
		s.File = subPath(x.Video, c.Subtitle.Suffix)
		note = "，已配好字幕（" + r.detail + "）"
		if r.state == SubTelegram {
			note = "，字幕来自 " + r.platform + "，" + r.detail
		}
	} else if x.Sub.File != "" {
		_ = os.Remove(x.Sub.File) // 改用画面自带的字幕，外挂的就不需要了
	}
	if temp != "" {
		s.Tries, s.Next = 1, e.now().Add(subWait(1))
		note += "。" + temp + "，先用这份，出来后自动换上"
	}
	set(s, note)
}

// auto 按默认顺序选字幕：内封简体、画面自带、内封繁体转简体、Telegram。
func (e *Engine) auto(ctx context.Context, sh *Show, x *Ep, chs, cht *parsed, ref []time.Duration, c config.Config, first bool) (*found, string) {
	skip := func(k string) bool { return slices.Contains(x.Sub.Skip, k) }
	if chs != nil && !skip("内封") {
		return inside(chs, nil), ""
	}
	if x.Info.SubForm == release.SubHard && (x.Info.CHS || x.Info.CHT) && len(x.Sub.Skip) == 0 {
		return hardSub(x), ""
	}
	if cht != nil && !skip("内封繁体") {
		return inside(nil, cht), ""
	}
	if e.tg == nil || !e.tg.Ready() {
		if first {
			e.Log("warn", sh.Name, "第 %s 集没有中文字幕，登录 Telegram 后会自动补上", EpLabel(x.N))
		}
		return nil, "等待登录 Telegram"
	}
	return e.fromTelegram(ctx, sh, x, ref, c)
}

func subWait(tries int) time.Duration {
	return min(time.Duration(10*math.Pow(1.6, float64(min(tries, 12))))*time.Minute, 12*time.Hour)
}

// retrySub 过一阵再找，间隔逐渐拉长；三周后放弃。
func (e *Engine) retrySub(id string, x *Ep, why string) {
	now := e.now()
	t := x.Sub.Tries + 1
	wait := subWait(t)
	st := SubWaiting
	if e.tg == nil || !e.tg.Ready() {
		// 还没登录 Telegram 时不计时也不放弃，登录后马上就找。
		e.editEp(id, x.N, func(x *Ep) {
			x.Sub.State, x.Sub.Next, x.Sub.Detail, x.Sub.Redo, x.Sub.Temp = st, time.Time{}, why, false, ""
		})
		return
	}
	if !x.DoneAt.IsZero() && now.Sub(x.DoneAt) > 21*24*time.Hour {
		st = SubFailed
	}
	sh := e.show(id)
	e.editEp(id, x.N, func(x *Ep) {
		x.Sub.State, x.Sub.Tries, x.Sub.Next, x.Sub.Detail, x.Sub.Redo, x.Sub.Temp = st, t, now.Add(wait), why, false, ""
	})
	if t == 1 && sh != nil {
		e.Log("info", sh.Name, "第 %s 集：%s，会定时再找", EpLabel(x.N), why)
	}
}

func (e *Engine) write(video string, f *ass.File, c config.Config) error {
	f.Restyle(c.Subtitle.Look)
	return config.WriteFile(subPath(video, c.Subtitle.Suffix), f.Bytes())
}

type parsed struct {
	t      mkv.Track
	f      *ass.File
	script string
	lines  int
}

func (p *parsed) label() string {
	if p.t.Name != "" {
		return p.t.Name
	}
	return p.t.Lang
}

func parseTracks(l []mkv.Track) []parsed {
	var out []parsed
	for _, t := range l {
		f, err := ass.FromMKV(t)
		if err != nil {
			continue
		}
		out = append(out, parsed{t: t, f: f, script: f.Script(), lines: len(f.Starts())})
	}
	return out
}

// choose 从内封轨道里挑出简体、繁体，以及用来核对时间轴的轨道。
func choose(l []parsed) (chs, cht *parsed, ref []time.Duration) {
	most := 0
	for _, p := range l {
		most = max(most, p.lines)
	}
	better := func(a, b *parsed) bool { // a 是否比 b 更合适
		if b == nil {
			return true
		}
		if x, y := bilingual(a), bilingual(b); x != y {
			return !x
		}
		if a.t.IsASS() != b.t.IsASS() {
			return a.t.IsASS()
		}
		return false
	}
	for i := range l {
		p := &l[i]
		if p.lines == most && ref == nil && most > 0 {
			ref = p.f.Starts()
		}
		if p.lines*2 < most {
			continue // 只翻译了招牌、歌词的轨道
		}
		switch p.script {
		case "chs":
			if better(p, chs) {
				chs = p
			}
		case "cht":
			if better(p, cht) {
				cht = p
			}
		}
	}
	return
}

func bilingual(p *parsed) bool {
	n := p.t.Name
	return strings.Contains(n, "日") || strings.Contains(n, "双语") || strings.Contains(strings.ToUpper(n), "JP")
}

type found struct {
	f              *ass.File // 画面自带字幕时为空
	name, platform string
	key, state     string
	shift          int
	checked        bool
	detail         string
}

// fromTelegram 在字幕频道里找这一集，返回已对好时间轴的简体字幕。
func (e *Engine) fromTelegram(ctx context.Context, sh *Show, x *Ep, ref []time.Duration, c config.Config) (*found, string) {
	w, since := tgWant(sh), subSince(sh)
	names := w.Names
	w.Episode, w.Sort = x.N, sortOf(sh.Subject, x.N)
	files, err := e.tg.Find(ctx, c.Subtitle.Channels, w, tgQueries(names), since, x.Info.Source)
	if err == nil && len(files) == 0 {
		files = e.guessTitle(ctx, sh, x, w, since, c)
	}
	if err != nil {
		return nil, "查找 Telegram 字幕失败：" + err.Error()
	}
	var backup *found
	tried := 0
	for _, f := range files {
		if slices.Contains(x.Sub.Skip, f.Name) || tried >= 6 {
			continue
		}
		tried++
		b, err := e.tg.Download(ctx, f)
		if err != nil {
			return nil, "下载 Telegram 字幕失败：" + err.Error()
		}
		s, err := ass.Parse(b)
		if err != nil {
			continue
		}
		switch s.Script() {
		case "chs":
		case "cht":
			s.Simplify()
		default:
			continue
		}
		id, p := tg.Platform(f.Parsed.Platform)
		if p == "" {
			id, p = "other", "未注明平台"
		}
		r := &found{f: s, name: f.Name, platform: p, key: subKey(id, f.Parsed.Lang), state: SubTelegram}
		if alignSub(r, ref, tg.Rank(f.Parsed, x.Info.Source) >= 100) {
			return r, ""
		}
		if backup == nil {
			backup = r
		}
	}
	if backup != nil {
		return backup, ""
	}
	return nil, "Telegram 上还没有这一集的简体字幕"
}

func sortOf(s bangumi.Subject, n float64) float64 {
	for _, x := range s.Episodes {
		if x.Ep == n {
			return x.Sort
		}
	}
	return 0
}

// tgQueries 生成搜索词：频道里的番名多为繁体，简繁都搜。去掉季数，由本地再精确匹配。
func tgQueries(names []string) []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len([]rune(s)) >= 2 && !slices.Contains(out, s) && len(out) < 4 {
			out = append(out, s)
		}
	}
	for _, n := range names[:min(len(names), 2)] {
		n = tg.StripSeason(n)
		add(zh.ToTraditional(n))
		add(zh.ToSimplified(n))
	}
	return out
}

// guessTitle 在译名完全不同时，让 AI 从近期文件里认出同一部番。
func (e *Engine) guessTitle(ctx context.Context, sh *Show, x *Ep, w tg.Want, since time.Time, c config.Config) []tg.File {
	ai := e.LLM()
	if !ai.Enabled() || x.Sub.Tries%4 != 1 {
		return nil
	}
	recent := x.DoneAt.Add(-48 * time.Hour)
	if since.After(recent) || x.DoneAt.IsZero() {
		recent = since
	}
	all, err := e.tg.Search(ctx, c.Subtitle.Channels, []string{EpLabel(x.N)}, recent)
	if err != nil {
		return nil
	}
	var titles []string
	for _, f := range all {
		if t := f.Parsed.Title; t != "" && f.Parsed.Episode == x.N && !slices.Contains(titles, t) {
			titles = append(titles, t)
		}
	}
	if len(titles) == 0 {
		return nil
	}
	t, err := ai.SameShow(ctx, w.Names, titles)
	if err != nil || t == "" {
		return nil
	}
	e.Log("info", sh.Name, "AI 判断 Telegram 上的《%s》是同一部番", t)
	e.edit(sh.ID, func(s *Show) { s.Learned = append(s.Learned, t) })
	w.Names = append(w.Names, t)
	var out []tg.File
	for _, f := range all {
		if w.Match(f.Parsed) {
			out = append(out, f)
		}
	}
	tg.SortFiles(out, x.Info.Source)
	return out
}

// ---- 用户操作 ----

func (e *Engine) ready(id string, n float64) (*Show, *Ep, error) {
	sh := e.show(id)
	if sh == nil || sh.Eps[EpKey(n)] == nil {
		return nil, nil, errors.New("找不到这一集")
	}
	x := sh.Eps[EpKey(n)]
	if x.State != EpDone {
		return nil, nil, errors.New("这一集还没有下载完")
	}
	return sh, x, nil
}

// ShiftSub 手动平移字幕。
func (e *Engine) ShiftSub(id string, n float64, ms int) error {
	defer e.lock(id)()
	sh, x, err := e.ready(id, n)
	if err != nil {
		return err
	}
	if x.Sub.File == "" {
		return errors.New("这一集没有可调整的字幕文件")
	}
	b, err := os.ReadFile(x.Sub.File)
	if err != nil {
		return err
	}
	f, err := ass.Parse(b)
	if err != nil {
		return err
	}
	f.Shift(time.Duration(ms) * time.Millisecond)
	if err := config.WriteFile(x.Sub.File, f.Bytes()); err != nil {
		return err
	}
	e.editEp(id, n, func(x *Ep) { x.Sub.Manual += ms })
	e.Log("info", sh.Name, "第 %s 集字幕平移 %+.1f 秒", EpLabel(n), float64(ms)/1000)
	return nil
}

// OtherSub 否决当前字幕，另找一个。
func (e *Engine) OtherSub(ctx context.Context, id string, n float64) error {
	defer e.lock(id)()
	_, x, err := e.ready(id, n)
	if err != nil {
		return err
	}
	key := x.Sub.From
	switch x.Sub.State {
	case SubEmbedded:
		key = "内封"
		if strings.Contains(x.Sub.Detail, "繁体") {
			key = "内封繁体"
		}
	case SubHard:
		key = "画面字幕"
	}
	e.editEp(id, n, func(x *Ep) {
		if key != "" && !slices.Contains(x.Sub.Skip, key) {
			x.Sub.Skip = append(x.Sub.Skip, key)
		}
		x.Sub.State, x.Sub.Tries, x.Sub.Next = SubNone, 0, time.Time{}
		x.SubPick = "auto"
	})
	e.subtitle(ctx, id, n, false)
	return nil
}

// UploadSub 使用用户自己提供的字幕。
func (e *Engine) UploadSub(id string, n float64, name string, b []byte) error {
	defer e.lock(id)()
	sh, x, err := e.ready(id, n)
	if err != nil {
		return err
	}
	f, err := ass.Parse(b)
	if err != nil {
		return fmt.Errorf("无法识别这个字幕文件：%w", err)
	}
	c := e.cfg.Get()
	if err := e.write(x.Video, f, c); err != nil {
		return err
	}
	e.editEp(id, n, func(x *Ep) {
		x.Sub = Sub{State: SubManual, File: subPath(x.Video, c.Subtitle.Suffix), From: name, Detail: "你上传的字幕，已套用样式", Skip: x.Sub.Skip}
	})
	e.Log("good", sh.Name, "第 %s 集已换成你上传的字幕", EpLabel(n))
	return nil
}

// Restyle 把当前样式重新套用到所有已生成的字幕。
func (e *Engine) Restyle() (count int, err error) {
	c := e.cfg.Get()
	var files []string
	e.db.view(func(s *State) {
		for _, sh := range s.Shows {
			for _, x := range sh.Eps {
				if x.Sub.File != "" {
					files = append(files, x.Sub.File)
				}
			}
		}
	})
	for _, p := range files {
		b, e1 := os.ReadFile(p)
		if e1 != nil {
			continue
		}
		f, e1 := ass.Parse(b)
		if e1 != nil {
			continue
		}
		f.Restyle(c.Subtitle.Look)
		if e1 := config.WriteFile(p, f.Bytes()); e1 != nil {
			err = e1
			continue
		}
		count++
	}
	return count, err
}

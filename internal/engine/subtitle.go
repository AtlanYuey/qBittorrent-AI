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
				if x.Sub.State == SubNone || (x.Sub.State == SubWaiting && ready && !now.Before(x.Sub.Next)) {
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
	done := func(s Sub, note string) {
		s.Skip = x.Sub.Skip
		e.editEp(id, n, func(x *Ep) { x.Sub = s })
		if note != "" {
			e.Log("good", sh.Name, "第 %s 集%s", EpLabel(n), note)
			if e.now().Sub(x.Published) < 72*time.Hour { // 补旧集时不逐集打扰
				e.notify(sh.Name, " 第 "+EpLabel(n)+" 集可以看了"+note)
			}
		}
	}
	if !c.Subtitle.Enabled {
		done(Sub{State: SubOff}, "")
		return
	}
	if !exists(x.Video) {
		done(Sub{State: SubFailed, Detail: "视频文件不在了"}, "")
		return
	}

	// 1. 视频里自带的字幕轨。
	var tracks []parsed
	if strings.EqualFold(filepath.Ext(x.Video), ".mkv") {
		l, err := mkv.Subtitles(x.Video)
		if err != nil {
			e.Log("warn", sh.Name, "第 %s 集读取内封字幕失败：%v", EpLabel(n), err)
		}
		tracks = parseTracks(l)
	}
	chs, cht, ref := choose(tracks)
	skip := func(k string) bool { return slices.Contains(x.Sub.Skip, k) }
	if chs != nil && !skip("内封") {
		if err := e.write(x.Video, chs.f, c); err != nil {
			e.retrySub(id, x, "写字幕失败："+err.Error())
			return
		}
		done(Sub{State: SubEmbedded, File: subPath(x.Video, c.Subtitle.Suffix), From: chs.label(), Checked: true, Detail: "取自视频内封简体字幕"}, "，已套用你的字幕样式")
		return
	}
	// 2. 画面自带中文：不需要也没法换。
	if x.Info.SubForm == release.SubHard && (x.Info.CHS || x.Info.CHT) && len(x.Sub.Skip) == 0 {
		d := "画面自带简体字幕，不能改样式"
		if !x.Info.CHS {
			d = "画面自带繁体字幕，不能改样式"
		}
		done(Sub{State: SubHard, Detail: d}, "，"+d)
		return
	}
	// 3. 只有繁体内封：转成简体。
	if cht != nil && !skip("内封繁体") {
		cht.f.Simplify()
		if err := e.write(x.Video, cht.f, c); err != nil {
			e.retrySub(id, x, "写字幕失败："+err.Error())
			return
		}
		done(Sub{State: SubEmbedded, File: subPath(x.Video, c.Subtitle.Suffix), From: cht.label(), Checked: true, Detail: "取自视频内封繁体字幕，已转成简体"}, "，繁体字幕已转成简体并套用你的样式")
		return
	}
	// 4. Telegram。
	if e.tg == nil || !e.tg.Ready() {
		if first {
			e.Log("warn", sh.Name, "第 %s 集没有中文字幕，登录 Telegram 后会自动补上", EpLabel(n))
		}
		e.editEp(id, n, func(x *Ep) { x.Sub.State, x.Sub.Detail, x.Sub.Next = SubWaiting, "等待登录 Telegram", time.Time{} })
		return
	}
	best, warn := e.fromTelegram(ctx, sh, x, ref, c)
	if best == nil {
		e.retrySub(id, x, warn)
		return
	}
	if err := e.write(x.Video, best.f, c); err != nil {
		e.retrySub(id, x, "写字幕失败："+err.Error())
		return
	}
	done(Sub{State: SubTelegram, File: subPath(x.Video, c.Subtitle.Suffix), From: best.name, Shift: best.shift, Checked: best.checked, Detail: best.detail}, "，字幕来自 Telegram（"+best.platform+"），"+best.detail)
}

// retrySub 过一阵再找，间隔逐渐拉长；三周后放弃。
func (e *Engine) retrySub(id string, x *Ep, why string) {
	now := e.now()
	t := x.Sub.Tries + 1
	wait := min(time.Duration(10*math.Pow(1.6, float64(min(t, 12))))*time.Minute, 12*time.Hour)
	st := SubWaiting
	if !x.DoneAt.IsZero() && now.Sub(x.DoneAt) > 21*24*time.Hour {
		st = SubFailed
	}
	sh := e.show(id)
	e.editEp(id, x.N, func(x *Ep) { x.Sub.State, x.Sub.Tries, x.Sub.Next, x.Sub.Detail = st, t, now.Add(wait), why })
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
	f              *ass.File
	name, platform string
	shift          int
	checked        bool
	detail         string
}

// fromTelegram 在字幕频道里找这一集，返回已对好时间轴的简体字幕。
func (e *Engine) fromTelegram(ctx context.Context, sh *Show, x *Ep, ref []time.Duration, c config.Config) (*found, string) {
	names := append([]string{sh.Name, sh.Subject.NameCN, sh.Subject.Name}, append(slices.Clone(sh.Subject.Aliases), sh.Learned...)...)
	w := tg.Want{Names: names, Season: sh.Season, Episode: x.N, Sort: sortOf(sh.Subject, x.N)}
	since := time.Time{}
	if d := sh.Subject.Start(); !d.IsZero() {
		since = d.Add(-3 * 24 * time.Hour)
	}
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
		p := f.Parsed.Platform
		if p == "" {
			p = "未注明平台"
		}
		r := &found{f: s, name: f.Name, platform: p}
		same := tg.Rank(f.Parsed, x.Info.Source) >= 100
		d, match := ass.Offset(ref, s.Starts(), 3*time.Minute)
		switch {
		case match >= 0.35:
			r.checked, r.detail = true, "时间轴已核对"
			if d.Abs() > 120*time.Millisecond {
				s.Shift(d)
				r.shift = int(d.Milliseconds())
				r.detail = fmt.Sprintf("时间轴已自动校准 %+.1f 秒", d.Seconds())
			}
			return r, ""
		case same:
			r.detail = "与视频同一来源，时间轴应当一致"
			return r, ""
		case len(ref) == 0:
			r.detail = "视频内没有可对照的字幕，时间轴未核对"
		default:
			r.detail = "时间轴和视频内的字幕对不上，建议检查"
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

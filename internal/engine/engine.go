// Package engine 是追番的核心：定时检查更新、选源、下载、改名、配字幕。
package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/AY-Anime/internal/bangumi"
	"github.com/AtlanYuey/AY-Anime/internal/chatgpt"
	"github.com/AtlanYuey/AY-Anime/internal/config"
	"github.com/AtlanYuey/AY-Anime/internal/llm"
	"github.com/AtlanYuey/AY-Anime/internal/netx"
	"github.com/AtlanYuey/AY-Anime/internal/picker"
	"github.com/AtlanYuey/AY-Anime/internal/qbit"
	"github.com/AtlanYuey/AY-Anime/internal/release"
	"github.com/AtlanYuey/AY-Anime/internal/source"
	"github.com/AtlanYuey/AY-Anime/internal/tg"
	"github.com/AtlanYuey/AY-Anime/internal/zh"
)

const (
	tag       = "追番助手" // 1.x 就在用，改了会认不出升级前的任务
	category  = "追番"
	stallZero = 3 * time.Hour  // 完全没有进度多久算没人做种
	stallPart = 24 * time.Hour // 下了一部分后停住多久算断种
)

// Telegram 是引擎用到的 Telegram 功能，便于测试时替换。
type Telegram interface {
	Ready() bool
	Find(ctx context.Context, channels []string, w tg.Want, queries []string, since time.Time, videoSource string) ([]tg.File, error)
	Search(ctx context.Context, channels, queries []string, since time.Time) ([]tg.File, error)
	Download(ctx context.Context, f tg.File) ([]byte, error)
	SendSelf(ctx context.Context, text string) error
}

// Engine 是后台引擎。
type Engine struct {
	cfg *config.Store
	db  *store
	tg  Telegram

	// Chat 是和用户的对话。
	Chat *Chat

	// StartQB 在 qBittorrent 没运行时尝试启动它，返回是否启动了。
	StartQB func() bool
	// Fetch 查询资源站，测试时可替换。
	Hub    *source.Hub
	AI     *llm.Health      // 每个 AI 的近况
	GPT    *chatgpt.Manager // 用 ChatGPT 账号登录
	Fetch  func(context.Context, source.Query, []source.Site) ([]source.Item, map[string]error)
	Latest func(context.Context, []source.Site) []source.Item

	mu        sync.Mutex
	qb        *qbit.Client
	qbKey     string
	live      map[string]qbit.Torrent
	qbErr     string
	qbVer     string
	siteErr   map[string]string // 已经提醒过用户的
	force     map[string]bool   // 用户点了“检查更新”，各站都重新搜一遍
	fedAt     time.Time
	dirMu     sync.Mutex
	placed    map[int]string // 番 → 已经处理好的文件夹，由 dirMu 保护
	locks     map[string]*sync.Mutex
	startQBAt time.Time // 最早什么时候可以再次尝试启动 qBittorrent
	wake      chan struct{}
	wakeSub   chan struct{}
	wakeFeed  chan struct{}
	now       func() time.Time
	watchers  map[chan struct{}]bool
}

// New 创建引擎。
func New(dir string, cfg *config.Store, t Telegram) (*Engine, error) {
	db, err := openStore(dir)
	if err != nil {
		return nil, err
	}
	e := &Engine{cfg: cfg, db: db, tg: t, Hub: source.NewHub(), AI: &llm.Health{}, live: map[string]qbit.Torrent{}, siteErr: map[string]string{}, force: map[string]bool{}, placed: map[int]string{}, wakeFeed: make(chan struct{}, 1),
		locks: map[string]*sync.Mutex{}, wake: make(chan struct{}, 1), wakeSub: make(chan struct{}, 1), now: time.Now, watchers: map[chan struct{}]bool{}}
	e.Fetch, e.Latest = e.Hub.Find, e.Hub.Latest
	e.AI.Changed = e.changed
	e.AI.Broken = func(name, why string) {
		e.Log("warn", "", "%s：%s。请到“设置 → AI”里处理，这段时间先用后面的 AI", name, why)
	}
	e.GPT = chatgpt.New(cfg)
	e.GPT.Changed = e.changed
	e.Chat = openChat(dir, e)
	return e, nil
}

// QB 返回按当前设置建立的 qBittorrent 客户端。
func (e *Engine) QB() *qbit.Client {
	c := e.cfg.Get().QB
	key := c.URL + "\x00" + c.User + "\x00" + string(c.Pass) + "\x00" + string(c.Key)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.qb == nil || e.qbKey != key {
		e.qb, e.qbKey = qbit.New(c.URL, c.User, string(c.Pass), string(c.Key)), key
	}
	return e.qb
}

func (e *Engine) lock(id string) func() {
	e.mu.Lock()
	l := e.locks[id]
	if l == nil {
		l = &sync.Mutex{}
		e.locks[id] = l
	}
	e.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// Subscribe 在状态变化时收到通知，给界面实时刷新用。
func (e *Engine) Subscribe() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	e.mu.Lock()
	e.watchers[c] = true
	e.mu.Unlock()
	return c, func() { e.mu.Lock(); delete(e.watchers, c); e.mu.Unlock() }
}

func (e *Engine) changed() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for c := range e.watchers {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (e *Engine) save(f func(*State)) {
	if err := e.db.update(f); err != nil {
		log.Printf("保存追番记录失败：%v", err)
	}
	e.changed()
}

// Log 记一条日志。
func (e *Engine) Log(level, show, format string, a ...any) {
	text := fmt.Sprintf(format, a...)
	log.Printf("[%s] %s %s", level, show, text)
	e.save(func(s *State) {
		s.Events = append(s.Events, Event{Time: e.now(), Level: level, Show: show, Text: text})
		if n := len(s.Events); n > 800 {
			s.Events = append([]Event(nil), s.Events[n-600:]...)
		}
	})
}

func (e *Engine) notify(show, text string) {
	c := e.cfg.Get().Notify
	msg := "《" + show + "》" + text
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if c.Telegram && e.tg != nil && e.tg.Ready() {
			if err := e.tg.SendSelf(ctx, msg); err != nil {
				log.Printf("Telegram 通知失败：%v", err)
			}
		}
		if c.Webhook != "" {
			if err := netx.PostJSON(ctx, c.Webhook, nil, map[string]string{"title": "AY-Anime", "text": msg, "content": msg}, nil); err != nil {
				log.Printf("Webhook 通知失败：%v", err)
			}
		}
	}()
}

// Run 运行后台循环，直到 ctx 结束。
func (e *Engine) Run(ctx context.Context) {
	var wg sync.WaitGroup
	loop := func(every time.Duration, wake <-chan struct{}, f func(context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				func() {
					defer func() {
						if r := recover(); r != nil {
							log.Printf("内部错误：%v", r)
						}
					}()
					f(ctx)
				}()
				select {
				case <-ctx.Done():
					return
				case <-time.After(every):
				case <-wake:
				}
			}
		}()
	}
	go e.missingDirs(ctx)
	go e.GPT.Keep(ctx)
	loop(20*time.Second, e.wakeFeed, e.feeds)
	loop(20*time.Second, e.wake, e.checkDue)
	loop(8*time.Second, nil, e.Monitor)
	loop(30*time.Second, e.wakeSub, e.subtitlesDue)
	wg.Wait()
}

func (e *Engine) poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) checkDue(ctx context.Context) {
	now := e.now()
	var due []string
	e.db.view(func(s *State) {
		for id, sh := range s.Shows {
			if !sh.Paused && !now.Before(sh.NextCheck) {
				due = append(due, id)
			}
		}
	})
	sort.Strings(due)
	for _, id := range due {
		if ctx.Err() != nil {
			return
		}
		e.Check(ctx, id)
	}
}

func (e *Engine) show(id string) *Show {
	var out *Show
	e.db.view(func(s *State) {
		if sh := s.Shows[id]; sh != nil {
			out = clone(sh)
		}
	})
	return out
}

func (e *Engine) edit(id string, f func(*Show)) {
	e.save(func(s *State) {
		if sh := s.Shows[id]; sh != nil {
			f(sh)
		}
	})
}

func (e *Engine) editEp(id string, n float64, f func(*Ep)) {
	e.edit(id, func(sh *Show) {
		k := EpKey(n)
		if sh.Eps[k] == nil {
			sh.Eps[k] = &Ep{N: n, State: EpWaiting}
		}
		f(sh.Eps[k])
	})
}

func (e *Engine) prefs(c config.Config) picker.Prefs {
	return picker.Prefs{Order: c.Order, Rippers: c.Rippers, Groups: c.Groups, Block: c.Block, HasTelegram: e.tg != nil && e.tg.Ready() && c.Subtitle.Enabled}
}

func matcher(sh *Show) *picker.Matcher {
	s := sh.Subject
	s.Aliases = append(slices.Clone(s.Aliases), sh.Learned...)
	return picker.NewMatcher(s, sh.Name)
}

// Check 检查一部番的更新，并把该下的集交给 qBittorrent。
func (e *Engine) Check(ctx context.Context, id string) {
	defer e.lock(id)()
	sh := e.show(id)
	if sh == nil {
		return
	}
	c := e.cfg.Get()
	now := e.now()

	// 每天更新一次番剧信息（集数、别名会变）。
	if now.Sub(sh.SubjectAt) > 24*time.Hour {
		if s, err := bangumi.Get(ctx, sh.Subject.ID); err == nil && s.ID != 0 {
			sh.Subject = s
			e.edit(id, func(x *Show) { x.Subject, x.SubjectAt = s, now })
		}
	}
	m := matcher(sh)
	sites := c.Sites()
	query := func() source.Query {
		m := m
		return source.Query{SubjectID: sh.Subject.ID, Names: m.SearchNames(), Age: e.searchAge(sh), Match: m.OK}
	}
	items, errs := e.Fetch(ctx, query(), sites)
	if names := m.Learn(items); len(names) > 0 {
		// 学到了新的罗马音写法：记下来，再搜一遍（Nyaa 上只有罗马音标题）。
		sh.Learned = append(sh.Learned, names...)
		e.edit(id, func(x *Show) { x.Learned = sh.Learned })
		m = matcher(sh)
		if more, errs2 := e.Fetch(ctx, query(), sites); len(more) >= len(items) {
			items, errs = more, errs2
		}
	}
	e.noteSites(sites)
	if ctx.Err() != nil {
		return
	}
	if len(items) == 0 {
		note := "还没有任何资源，会持续检查"
		if len(errs) > 0 {
			note = "有资源站暂时读不到，会自动重试"
		}
		e.edit(id, func(x *Show) { x.Note, x.LastCheck, x.NextCheck = note, now, now.Add(e.interval(x, c, now)) })
		return
	}
	// 去掉确认没人做种的。
	bad := map[string]bool{}
	for _, h := range sh.Bad {
		bad[h] = true
	}
	items = slices.DeleteFunc(items, func(it source.Item) bool { return bad[it.Hash] })

	res := picker.Analyze(items, m, e.prefs(c), now)
	wait := time.Duration(c.WaitHours * float64(time.Hour))
	e.learnRippers(sh, res, c)
	primary := e.lockPrimary(sh, res, wait, now, errs)

	eps := map[float64]bool{}
	for n := range res.First {
		eps[n] = true
	}
	for _, x := range sh.Subject.Episodes {
		if t, err := time.Parse("2006-01-02", x.AirDate); err == nil && t.After(now) {
			continue
		}
		eps[x.Ep] = true
	}
	known := map[float64]bool{}
	for _, x := range sh.Subject.Episodes {
		known[x.Ep] = true
	}
	var order []float64
	for n := range eps {
		if n >= sh.From && (n == math.Trunc(n) || known[n]) {
			order = append(order, n)
		}
	}
	sort.Float64s(order)
	var waiting int
	var qbErr error
	name := sh.Name
	batches := map[string][]float64{} // 合集标题 → 这次用到的集数，合并成一条动态
	defer func() {
		for title, eps := range batches {
			e.Log("info", name, "第 %s 集从合集里下载：%s", EpRanges(eps), title)
		}
	}()
	for _, n := range order {
		cur := sh.Eps[EpKey(n)]
		var ch *picker.Choice
		switch {
		case cur == nil || cur.State == EpWaiting || cur.State == "":
			ch = res.Choose(n, primary, wait, now)
			if ch == nil {
				continue
			}
			if ch.Item.Hash == "" {
				waiting++
				note := fmt.Sprintf("等待主源，%s 后改用备用源", ch.WaitTill.Local().Format("1月2日 15:04"))
				if primary == nil {
					note = fmt.Sprintf("刚出现，%s 前先看有没有更好的来源", ch.WaitTill.Local().Format("1月2日 15:04"))
				}
				e.editEp(id, n, func(x *Ep) { x.WaitTill, x.Note = ch.WaitTill, note })
				continue
			}
		case cur.State == EpDone && cur.Old == nil && c.Upgrade && !cur.Batch:
			it, ok := res.Has(primary, n)
			if !ok || it.Hash == cur.Hash {
				continue
			}
			better := it.Info.Version > cur.Info.Version && zh.Key(it.Info.Group) == zh.Key(cur.Info.Group) && it.Info.Source == cur.Info.Source
			if !cur.Fallback && !better {
				continue
			}
			ch = &picker.Choice{Item: it, Track: primary}
		case cur.State == EpDownloading && e.stalled(cur, now):
			alt := res.Choose(n, primary, 0, now)
			if alt == nil || alt.Item.Hash == "" || alt.Item.Hash == cur.Hash {
				rest := slices.DeleteFunc(slices.Clone(items), func(it source.Item) bool { return it.Hash == cur.Hash })
				alt = picker.Analyze(rest, m, e.prefs(c), now).Choose(n, primary, 0, now)
			}
			if alt == nil || alt.Item.Hash == "" || alt.Item.Hash == cur.Hash {
				continue // 没有别的可换，继续等
			}
			e.Log("warn", sh.Name, "第 %s 集没有人做种，换成 %s", EpLabel(n), alt.Item.Title)
			if !cur.Adopted && !cur.Batch {
				_ = e.QB().Delete(ctx, cur.Hash, true)
			}
			e.edit(id, func(x *Show) { x.Bad = append(x.Bad, cur.Hash) })
			ch = alt
			ch.Fallback = true
		default:
			continue
		}
		if err := e.add(ctx, sh, n, ch, c); err != nil {
			qbErr = err
			break
		}
		if ch.Batch {
			batches[ch.Item.Title] = append(batches[ch.Item.Title], n)
		}
		sh = e.show(id) // 合集会一次更新多集
		if sh == nil {
			return
		}
	}

	e.edit(id, func(x *Show) {
		x.LastCheck, x.Tracks = now, res.Tracks
		if len(x.Tracks) > 30 {
			x.Tracks = x.Tracks[:30]
		}
		x.Note = ""
		switch {
		case qbErr != nil:
			x.Note = qbErr.Error()
		case x.Primary == nil && len(res.Tracks) > 0:
			x.Note = "正在观察来源，稍后锁定主源"
		case waiting > 0:
			x.Note = "正在等待主源更新"
		}
		was := x.Finished
		x.Finished = finished(x, now)
		if x.Finished && !was {
			defer func() { go e.Log("good", x.Name, "全部 %d 集已齐，停止频繁检查", x.Subject.Total) }()
		}
		x.NextCheck = now.Add(e.interval(x, c, now))
		if qbErr != nil {
			x.NextCheck = now.Add(time.Minute)
		}
	})
}

// lockPrimary 决定主源，需要时更换，并返回它在本次结果里的线路。
func (e *Engine) lockPrimary(sh *Show, res picker.Result, wait time.Duration, now time.Time, errs map[string]error) *picker.Track {
	cur := func() *picker.Track {
		if sh.Primary == nil {
			return nil
		}
		if t := res.Find(sh.Primary.Key); t != nil {
			return t
		}
		for _, t := range res.Tracks {
			if zh.Key(t.Group) == zh.Key(sh.Primary.Group) && t.Source == sh.Primary.Source {
				return t
			}
		}
		return nil
	}()
	best := res.Best()
	set := func(t *picker.Track, why string) *picker.Track {
		s := Source{Key: t.Key, Group: t.Group, Source: t.Source, Sub: t.Sub, Resolution: t.Resolution, Sites: sitesOf(t)}
		old := sh.Primary
		sh.Primary = &s
		e.edit(sh.ID, func(x *Show) { x.Primary, x.Pinned = &s, false })
		if old == nil {
			e.Log("good", sh.Name, "已锁定来源：%s。%s", s, strings.Join(t.Reasons, "，"))
		} else {
			e.Log("warn", sh.Name, "%s，来源从 %s 换成 %s", why, old, s)
			e.notify(sh.Name, why+"，来源已自动换成 "+s.String())
		}
		return t
	}
	if sh.Primary == nil {
		if res.Lockable(best, wait, now) {
			return set(best, "")
		}
		return nil
	}
	if cur != nil {
		if l := sitesOf(cur); !slices.Equal(l, sh.Primary.Sites) {
			e.edit(sh.ID, func(x *Show) {
				if x.Primary != nil {
					x.Primary.Sites = l
				}
			})
			sh.Primary.Sites = l
		}
	}
	// 主源所在的站读不到时信息不全，不做换源判断。
	blind := len(errs) > 0 && len(sh.Primary.Sites) == 0
	for _, s := range sh.Primary.Sites {
		blind = blind || errs[s] != nil
	}
	if sh.Pinned || best == nil || blind {
		return cur
	}
	if cur == nil || res.Dead(cur, now) {
		if cur != best && res.Lockable(best, wait, now) {
			return set(best, "原来源已断更")
		}
		return cur
	}
	// 开播前三集是观察期，出现明显更好的来源就换，之后不再动。
	if len(res.First) <= 3 && best != cur && res.Lockable(best, wait, now) {
		switch {
		case best.Tier < cur.Tier, best.Tier == cur.Tier && best.Rank < cur.Rank:
			return set(best, "出现了优先级更高的来源")
		case best.Tier == cur.Tier && best.Rank == cur.Rank && best.Quality > cur.Quality*1.3 && best.Score >= cur.Score+15:
			return set(best, "出现了画面更精细的来源")
		}
	}
	return cur
}

func (e *Engine) stalled(x *Ep, now time.Time) bool {
	if x.Moved.IsZero() || x.Old != nil {
		return false
	}
	if x.Progress <= 0 {
		return now.Sub(x.Moved) > stallZero
	}
	return now.Sub(x.Moved) > stallPart
}

// finished 判断是否已追完：正片都有了，而且没有等待替换的备用源。
func finished(sh *Show, now time.Time) bool {
	total := sh.Subject.Total
	if total == 0 || len(sh.Subject.Episodes) < total {
		return false
	}
	var last time.Time
	for _, x := range sh.Subject.Episodes {
		if x.Ep < sh.From {
			continue
		}
		t, err := time.Parse("2006-01-02", x.AirDate)
		if err != nil {
			return false
		}
		if t.After(last) {
			last = t
		}
		ep := sh.Eps[EpKey(x.Ep)]
		if ep == nil || (ep.State != EpDone && ep.State != EpRemoved) {
			return false
		}
		if ep.Fallback && now.Sub(t) < 21*24*time.Hour {
			return false
		}
	}
	return now.After(last)
}

// interval 决定多久后再检查：接近更新时间时勤一些，平时少一些，不给资源站添负担。
func (e *Engine) interval(sh *Show, c config.Config, now time.Time) time.Duration {
	normal := time.Duration(max(c.PollMinutes, 5)) * time.Minute
	if sh.Finished {
		return 24 * time.Hour
	}
	// 有正在等主源的集：每 5 分钟看一次。
	for _, x := range sh.Eps {
		if x.State == EpWaiting && x.WaitTill.After(now) {
			return 5 * time.Minute
		}
	}
	// 按主源以往的发布时间估计下一集。
	var last time.Time
	if sh.Primary != nil {
		for _, x := range sh.Eps {
			if t := x.Published; !x.Fallback && t.After(last) {
				last = t
			}
		}
	}
	today := now.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	yesterday := now.Add(-24 * time.Hour).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	airing, near := false, false
	for _, x := range sh.Subject.Episodes {
		if x.AirDate >= today {
			airing = true
		}
		if x.AirDate == today || x.AirDate == yesterday {
			if ep := sh.Eps[EpKey(x.Ep)]; ep == nil || ep.State == EpWaiting {
				near = true
			}
		}
	}
	if near {
		if !last.IsZero() {
			// 同一时刻前后 40 分钟内每 3 分钟查一次。
			d := now.Sub(last) % (24 * time.Hour)
			if d < 40*time.Minute || d > 24*time.Hour-40*time.Minute {
				return 3 * time.Minute
			}
		}
		return min(normal, 10*time.Minute)
	}
	if !airing && len(sh.Subject.Episodes) > 0 {
		return max(normal, time.Hour) // 已完结但还缺集
	}
	return normal
}

// add 把一集交给 qBittorrent。
func (e *Engine) add(ctx context.Context, sh *Show, n float64, ch *picker.Choice, c config.Config) error {
	it := ch.Item
	q := e.QB()
	old, exists, err := q.Get(ctx, it.Hash)
	if err != nil {
		return err
	}
	adopted := false
	switch {
	case !exists:
		if err := os.MkdirAll(sh.Dir, 0o755); err != nil {
			return fmt.Errorf("无法创建文件夹 %s：%v", sh.Dir, err)
		}
		opt := qbit.AddOptions{SavePath: sh.Dir, Category: category, Tags: []string{tag, strings.ReplaceAll(sh.Name, ",", "，")},
			Ratio: c.SeedRatio, SeedMinutes: int(c.SeedDays * 24 * 60), StopAtMetadata: ch.Batch}
		// 有 .torrent 就直接上传，比磁力链接开始得快也更可靠。
		var body []byte
		if it.Torrent != "" {
			if b, err := netx.Get(ctx, it.Torrent); err == nil && len(b) > 0 && b[0] == 'd' {
				body = b
			}
		}
		if err := q.Add(ctx, it.Link(), body, opt); err != nil {
			return err
		}
	case strings.Contains(old.Tags, tag):
		// 本来就是程序加的（例如重装后），直接接管。
	default:
		adopted = true
		if err := q.AddTags(ctx, it.Hash, tag); err != nil {
			return err
		}
	}
	now := e.now()
	set := func(x *Ep) {
		if x.State == EpDone && x.Hash != "" && x.Hash != it.Hash {
			x.Old = &Old{Hash: x.Hash, Video: x.Video, Sub: x.Sub.File, Adopted: x.Adopted, Batch: x.Batch}
		}
		x.State, x.Hash, x.Title, x.Info, x.Published, x.Note = EpDownloading, it.Hash, it.Title, it.Info, it.Published, ""
		x.Fallback, x.Batch, x.BatchSet, x.Adopted = ch.Fallback, ch.Batch, false, adopted
		x.Added, x.Moved, x.Progress, x.WaitTill = now, now, 0, time.Time{}
		if x.Born.IsZero() {
			x.Born = born(it.Published, now)
		}
	}
	e.edit(sh.ID, func(s *Show) {
		k := EpKey(n)
		if s.Eps[k] == nil {
			s.Eps[k] = &Ep{N: n}
		}
		set(s.Eps[k])
	})
	what := "开始下载"
	switch {
	case sh.Eps[EpKey(n)] != nil && sh.Eps[EpKey(n)].State == EpDone:
		what = "主源已补上，下载后自动替换"
	case ch.Batch:
		return nil // 由 check 合并成一条
	case ch.Fallback:
		what = "主源还没有，先用备用源"
	}
	e.Log("info", sh.Name, "第 %s 集%s：%s", EpLabel(n), what, it.Title)
	return nil
}

// ---- 用户操作 ----

// Add 开始追一部番。typed 是用户自己的写法。
func (e *Engine) Add(ctx context.Context, subjectID int, typed string, from float64) (*Show, error) {
	id := fmt.Sprintf("b%d", subjectID)
	if s := e.show(id); s != nil {
		return s, fmt.Errorf("《%s》已经在追了", s.Name)
	}
	c := e.cfg.Get()
	if c.Root == "" {
		return nil, errors.New("请先在“设置”里选好保存位置")
	}
	s, err := bangumi.Get(ctx, subjectID)
	if err != nil {
		return nil, fmt.Errorf("读取番剧信息失败：%w", err)
	}
	now := e.now()
	sh := &Show{ID: id, Subject: s, Name: DisplayName(s, typed), Added: now, From: from, SubjectAt: now, NextCheck: now, Eps: map[string]*Ep{}, Note: "正在查找资源"}
	sh.Season = 1
	for _, n := range append([]string{s.NameCN, s.Name}, s.Aliases...) {
		if k := release.SeasonOf(n); k > 0 {
			sh.Season = k
			break
		}
	}
	// 用户可能已经建好了文件夹，只是译名不一样。
	p := subjectSpot(s, typed)
	e.place(ctx, []*spot{p})
	if sh.Dir = p.dir; p.err != nil {
		return nil, fmt.Errorf("无法创建文件夹 %s：%v", p.dir, p.err)
	}
	if n := filepath.Base(p.dir); p.rest == "" && zh.Key(n) == zh.Key(sh.Name) {
		sh.Name = n
	}
	clash := ""
	e.db.view(func(st *State) {
		for _, x := range st.Shows {
			if x.ID != id && strings.EqualFold(x.Dir, sh.Dir) {
				clash = x.Name
			}
		}
	})
	if clash != "" {
		sh.Dir += fmt.Sprintf(" (%d)", subjectID)
	}
	e.save(func(st *State) { st.Shows[id] = sh })
	e.Log("good", sh.Name, "已加入追番，保存到 %s", sh.Dir)
	e.poke()
	return clone(sh), nil
}

// CheckNow 立刻到各个资源站重新找一遍；id 为空时检查全部。
func (e *Engine) CheckNow(id string) {
	e.mu.Lock()
	e.db.view(func(s *State) {
		for k := range s.Shows {
			if id == "" || k == id {
				e.force[k] = true
			}
		}
	})
	e.fedAt = time.Time{}
	e.mu.Unlock()
	select {
	case e.wakeFeed <- struct{}{}:
	default:
	}
	e.Recheck(id)
}

// Recheck 用已经读到的资源重新判断一遍，设置改变后用。
func (e *Engine) Recheck(id string) {
	e.save(func(s *State) {
		for k, sh := range s.Shows {
			if id == "" || k == id {
				sh.NextCheck = time.Time{}
			}
		}
	})
	e.poke()
}

// Pause 暂停或继续。
func (e *Engine) Pause(id string, paused bool) {
	e.edit(id, func(s *Show) { s.Paused = paused; s.NextCheck = time.Time{} })
	e.poke()
}

// See 把几集标为看过，或者改回没看。还没开始下载的集不理会。
func (e *Engine) See(id string, eps []float64, on bool) error {
	n := 0
	e.edit(id, func(s *Show) {
		for _, x := range eps {
			if y := s.Eps[EpKey(x)]; y != nil && y.Landed() {
				y.Seen = on
				n++
			}
		}
	})
	if n == 0 {
		return errors.New("这一集还没有更新")
	}
	return nil
}

// Switch 由用户指定主源；key 为空时恢复自动选择。
func (e *Engine) Switch(id, key string) error {
	defer e.lock(id)()
	sh := e.show(id)
	if sh == nil {
		return errors.New("找不到这部番")
	}
	if key == "" {
		e.edit(id, func(s *Show) { s.Primary, s.Pinned, s.NextCheck = nil, false, time.Time{} })
		e.Log("info", sh.Name, "已恢复自动选择来源")
		e.poke()
		return nil
	}
	for _, t := range sh.Tracks {
		if t.Key == key {
			src := &Source{Key: t.Key, Group: t.Group, Source: t.Source, Sub: t.Sub, Resolution: t.Resolution, Sites: sitesOf(t)}
			e.edit(id, func(s *Show) {
				s.Primary, s.Pinned, s.NextCheck = src, true, time.Time{}
				for _, x := range s.Eps {
					x.WaitTill = time.Time{}
				}
			})
			e.Log("info", sh.Name, "来源改为 %s，已下载的集不变", src)
			e.poke()
			return nil
		}
	}
	return errors.New("找不到这个来源，请先检查一次更新")
}

// Redo 重新下载一集；other 为 true 时不再用现在这个种子。
func (e *Engine) Redo(ctx context.Context, id string, n float64, other bool) error {
	defer e.lock(id)()
	sh := e.show(id)
	if sh == nil || sh.Eps[EpKey(n)] == nil {
		return errors.New("找不到这一集")
	}
	x := sh.Eps[EpKey(n)]
	if x.Hash != "" && !x.Adopted && !x.Batch {
		if err := e.QB().Delete(ctx, x.Hash, true); err != nil {
			return err
		}
	}
	if o := x.Old; o != nil && !o.Adopted && !o.Batch {
		_ = e.QB().Delete(ctx, o.Hash, true)
	}
	if x.Sub.File != "" {
		_ = os.Remove(x.Sub.File)
	}
	e.edit(id, func(s *Show) {
		if other && x.Hash != "" {
			s.Bad = append(s.Bad, x.Hash)
		} else {
			s.Bad = slices.DeleteFunc(s.Bad, func(h string) bool { return h == x.Hash })
		}
		s.Eps[EpKey(n)] = &Ep{N: n, State: EpWaiting, Born: x.Born, Seen: x.Seen}
		s.Finished, s.NextCheck = false, time.Time{}
	})
	e.Log("info", sh.Name, "重新下载第 %s 集", EpLabel(n))
	e.poke()
	return nil
}

// Remove 不再追这部番；files 为 true 时连同程序下载的文件一起删除。
func (e *Engine) Remove(ctx context.Context, id string, files bool) error {
	defer e.lock(id)()
	sh := e.show(id)
	if sh == nil {
		return errors.New("找不到这部番")
	}
	if files {
		q := e.QB()
		seen := map[string]bool{}
		for _, x := range sh.Eps {
			if o := x.Old; o != nil && !o.Adopted {
				_ = q.Delete(ctx, o.Hash, true)
			}
			if x.Hash != "" && !x.Adopted && !seen[x.Hash] {
				seen[x.Hash] = true
				if err := q.Delete(ctx, x.Hash, true); err != nil {
					return err
				}
			}
			if x.Sub.File != "" {
				_ = os.Remove(x.Sub.File)
			}
		}
		time.AfterFunc(5*time.Second, func() { _ = os.Remove(sh.Dir) }) // 只有空文件夹才删得掉
	}
	e.save(func(s *State) { delete(s.Shows, id) })
	e.Log("info", sh.Name, "已停止追番")
	return nil
}

// LLM 返回按当前设置排好的 AI，前一个没反应会自动换下一个。
func (e *Engine) LLM() llm.Group {
	c := e.cfg.Get()
	g := llm.Group{Health: e.AI, Wait: time.Duration(c.AIWait) * time.Second}
	same := map[string]int{}
	for _, a := range c.AIs {
		_, n := llm.Label(a.Provider, a.Kind, a.BaseURL)
		same[n]++
	}
	for _, a := range c.AIs {
		_, n := llm.Label(a.Provider, a.Kind, a.BaseURL)
		if same[n] > 1 { // 同一家接了好几个模型
			n += " " + a.Model
		}
		x := llm.Client{Kind: a.Kind, BaseURL: a.BaseURL, Key: string(a.Key), Model: a.Model}
		if a.Kind == llm.ChatGPT.Kind {
			x = e.GPT.Client(a.Account, a.Model)
		}
		x.ID, x.Name, x.Vision = a.ID, n, a.Vision
		g.List = append(g.List, x)
	}
	return g
}

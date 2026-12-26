// Package picker 把一部番的所有发布归成“线路”（同一个组、同一个来源、同一种字幕），再按偏好排序选源。
package picker

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// TierFansub 和 TierOther 是来源顺序里的两个特殊项。
const (
	TierFansub = "字幕组"
	TierOther  = "其他"
)

// Prefs 是选源偏好。
type Prefs struct {
	Order       []string // 来源优先级，例如 CR、B-Global、Baha、字幕组
	Rippers     []string // 搬运组：直接搬 CR、B-Global、Baha 片源的组，越靠前越优先
	Groups      []string // 偏好的字幕组，越靠前越优先
	Block       []string // 不要的发布组
	HasTelegram bool     // 能否从 Telegram 补字幕
}

// Track 是一条线路。
type Track struct {
	Key        string                  `json:"key"`
	Group      string                  `json:"group"`
	Source     string                  `json:"source"`
	Sub        string                  `json:"sub"`
	Resolution int                     `json:"resolution"`
	Codec      string                  `json:"codec"`
	Ten        bool                    `json:"ten"`
	Size       int64                   `json:"size"`    // 一集通常多大
	Quality    float64                 `json:"quality"` // 0～1，和同一集的其他字幕组比画面有多精细
	Rank       int                     `json:"rank"`    // 在搬运组里排第几，从 0 开始
	Tier       int                     `json:"tier"`
	TierName   string                  `json:"tierName"`
	Score      float64                 `json:"score"`
	Eligible   bool                    `json:"eligible"` // 适合作为主源
	LagHours   float64                 `json:"lagHours"` // 比最早的发布晚多久（中位数）
	Reasons    []string                `json:"reasons"`
	Eps        map[float64]source.Item `json:"-"`
	Numbers    []float64               `json:"numbers"`
}

// Result 是一次分析的结果。
type Result struct {
	Tracks  []*Track
	First   map[float64]time.Time // 每集最早出现的时间
	Batches []source.Item         // 合集，从好到差
	Ended   time.Time             // 最后一集的播出日期，未完结或未知时为零值
}

// Find 按 key 查线路。
func (r Result) Find(key string) *Track {
	for _, t := range r.Tracks {
		if t.Key == key {
			return t
		}
	}
	return nil
}

// Best 返回最适合当主源的线路。
func (r Result) Best() *Track {
	for _, t := range r.Tracks {
		if t.Eligible {
			return t
		}
	}
	return nil
}

// Matcher 判断一条发布是不是这部番。
type Matcher struct {
	Subject bangumi.Subject
	keys    []string
	season  int
	notOK   time.Time
}

// NewMatcher 建立匹配器，extra 是用户另外给的名字。
func NewMatcher(s bangumi.Subject, extra ...string) *Matcher {
	m := &Matcher{Subject: s}
	seen := map[string]bool{}
	for _, n := range append(append([]string{s.NameCN, s.Name}, s.Aliases...), extra...) {
		if m.season == 0 {
			m.season = release.SeasonOf(n)
		}
		k := zh.Key(n)
		// 太短的别名（如 “FX”）会误伤其他番。
		if n := len([]rune(k)); n < 3 || (isASCII(k) && n < 6) || seen[k] {
			continue
		}
		seen[k] = true
		m.keys = append(m.keys, k)
	}
	if m.season == 0 {
		m.season = 1
	}
	if d := s.Start(); !d.IsZero() {
		m.notOK = d.Add(-7 * 24 * time.Hour)
	}
	return m
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

// OK 判断是否匹配。
func (m *Matcher) OK(it source.Item) bool {
	if it.SubjectID != 0 && it.SubjectID == m.Subject.ID {
		return true
	}
	if it.SubjectID != 0 && m.Subject.ID != 0 {
		return false
	}
	if !m.notOK.IsZero() && it.Published.Before(m.notOK) {
		return false
	}
	if it.Info.Season > 0 && it.Info.Season != m.season {
		return false
	}
	t := it.Key
	if t == "" {
		t = zh.Key(it.Title)
	}
	for _, k := range m.keys {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}

// Learn 从已匹配的发布标题里学习罗马音写法：至少两个不同的组都这么写才采用。
func (m *Matcher) Learn(items []source.Item) []string {
	groups := map[string]map[string]bool{}
	name := map[string]string{}
	spell := map[string]int{} // 每种拼写出现的次数，取最常见的
	for _, it := range items {
		if !m.OK(it) {
			continue
		}
		for _, n := range release.LatinNames(it.Title) {
			k := zh.Key(n)
			if groups[k] == nil {
				groups[k] = map[string]bool{}
			}
			if spell[n]++; spell[n] > spell[name[k]] {
				name[k] = n
			}
			groups[k][zh.Key(it.Info.Group)] = true
		}
	}
	var out []string
	for k, g := range groups {
		known := false
		for _, x := range m.keys {
			known = known || strings.Contains(k, x)
		}
		if len(g) >= 2 && !known {
			out = append(out, name[k])
		}
	}
	sort.Slice(out, func(a, b int) bool { return len(groups[zh.Key(out[a])]) > len(groups[zh.Key(out[b])]) })
	return out[:min(len(out), 3)]
}

// SearchNames 给资源站搜索用：先中文名，再罗马音 / 原名。
func (m *Matcher) SearchNames() []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		for _, o := range out {
			if zh.Key(o) == zh.Key(s) {
				return
			}
		}
		if s != "" {
			out = append(out, s)
		}
	}
	add(m.Subject.NameCN)
	for _, a := range m.Subject.Aliases {
		if isASCII(a) && len(a) >= 6 {
			add(a)
			break
		}
	}
	add(m.Subject.Name)
	return out
}

func trackKey(it source.Item) string {
	in := it.Info
	lang := ""
	if in.CHS {
		lang += "S"
	}
	if in.CHT {
		lang += "T"
	}
	if in.Multi {
		lang += "M"
	}
	return strings.Join([]string{zh.Key(in.Group), in.Source, string(in.SubForm) + lang, fmt.Sprint(in.Resolution), in.Codec}, "|")
}

var reJoint = regexp.MustCompile(`\s*[&＆+/／、×·|]\s*`)

// indexKey 找一个组在名单里排第几，没有时返回 -1。联合发布（A&B）里有一个在名单里就算。
func indexKey(list []string, name string) int {
	k := zh.Key(name)
	if k == "" {
		return -1
	}
	var parts []string
	for _, p := range reJoint.Split(name, -1) {
		parts = append(parts, zh.Key(p))
	}
	for i, n := range list {
		x := zh.Key(n)
		// 短的英文名（ANi）只认完全一样的，免得把 AniBT 之类也算进来。
		if x != "" && (x == k || slices.Contains(parts, x) || !(isASCII(x) && len(x) < 6) && strings.Contains(k, x)) {
			return i
		}
	}
	return -1
}

// InGroups 判断一个组在不在名单里。
func InGroups(list []string, name string) bool { return indexKey(list, name) >= 0 }

// Platform 判断是不是直接搬运的平台片源。
func Platform(src string) bool { return src == "CR" || src == "B-Global" || src == "Baha" }

func usable(it source.Item, p Prefs) bool {
	in := it.Info
	return !in.Dub && !in.TVRaw && !(in.Resolution > 0 && in.Resolution < 720) && indexKey(p.Block, in.Group) < 0
}

func tierOf(in release.Info, order []string) (int, string) {
	name := in.Source
	if name == "" {
		name = TierOther
		if in.CHS || in.CHT {
			name = TierFansub
		}
	}
	for i, o := range order {
		if strings.EqualFold(o, name) {
			return i, name
		}
	}
	// 字幕组用了别的片源（网飞、蓝光……），仍然是字幕组。
	if in.CHS || in.CHT {
		for i, o := range order {
			if o == TierFansub {
				return i, TierFansub
			}
		}
	}
	return len(order), name
}

// Analyze 分析所有发布。
func Analyze(items []source.Item, m *Matcher, p Prefs, now time.Time) Result {
	res := Result{First: map[float64]time.Time{}}
	total := 0.0
	for _, x := range m.Subject.Episodes {
		total = math.Max(total, x.Ep)
		if t, err := time.Parse("2006-01-02", x.AirDate); err == nil && t.After(res.Ended) {
			res.Ended = t
		}
	}
	if !now.After(res.Ended) {
		res.Ended = time.Time{}
	}
	by := map[string]*Track{}
	raw := map[string][]source.Item{}
	for _, it := range items {
		if !m.OK(it) || !usable(it, p) {
			continue
		}
		if it.Info.Batch {
			if total > 0 && float64(it.Info.From) > total {
				continue // 连续编号的下一季
			}
			res.Batches = append(res.Batches, it)
			continue
		}
		if it.Info.Episode < 0 {
			continue
		}
		k := trackKey(it)
		raw[k] = append(raw[k], it)
	}
	for k, list := range raw {
		in := list[len(list)-1].Info
		t := &Track{Key: k, Group: in.Group, Source: in.Source, Sub: in.SubLabel(), Resolution: in.Resolution, Codec: in.Codec, Eps: map[float64]source.Item{}}
		if Platform(in.Source) {
			if t.Rank = indexKey(p.Rippers, in.Group); t.Rank < 0 {
				t.Rank = len(p.Rippers)
			}
		}
		if t.Group == "" {
			t.Group = "未署名"
		}
		t.Tier, t.TierName = tierOf(in, p.Order)
		if !in.CHS && !in.CHT && !p.HasTelegram {
			t.Tier += 100 // 没有中文字幕又没处补，排到最后
		}
		conv := m.numbering(list, !res.Ended.IsZero() && now.Sub(res.Ended) > 21*24*time.Hour)
		for _, it := range list {
			n, ok := conv(it.Info.Episode)
			if !ok {
				continue
			}
			if old, has := t.Eps[n]; has && old.Info.Version >= it.Info.Version {
				continue
			}
			t.Eps[n] = it
			if f, has := res.First[n]; !has || it.Published.Before(f) {
				res.First[n] = it.Published
			}
		}
		if len(t.Eps) > 0 {
			by[k] = t
		}
	}
	fine := map[float64]float64{} // 每一集里最精细的有多精细
	for _, t := range by {
		if t.TierName == TierFansub {
			for n, it := range t.Eps {
				fine[n] = math.Max(fine[n], fineness(it))
			}
		}
	}
	for _, t := range by {
		t.score(res.First, fine, p, now)
		res.Tracks = append(res.Tracks, t)
	}
	sort.Slice(res.Tracks, func(a, b int) bool {
		x, y := res.Tracks[a], res.Tracks[b]
		switch {
		case x.Tier != y.Tier:
			return x.Tier < y.Tier
		case x.Rank != y.Rank:
			return x.Rank < y.Rank
		case x.Score != y.Score:
			return x.Score > y.Score
		case x.LagHours != y.LagHours:
			return x.LagHours < y.LagHours // 条件一样时，先发布的优先
		}
		return x.Key < y.Key
	})
	sort.SliceStable(res.Batches, func(a, b int) bool {
		return batchScore(res.Batches[a], total, p) > batchScore(res.Batches[b], total, p)
	})
	return res
}

var reVol = regexp.MustCompile(`(?i)\bvol\b|第?[一二三四五六七八九十\d]+\s*卷`)

func batchScore(it source.Item, total float64, p Prefs) float64 {
	in := it.Info
	v := 0.0
	switch {
	case in.CHS && in.SubForm == release.SubSoft:
		v += 45
	case in.CHS:
		v += 30
	case in.CHT:
		v += 10
	case p.HasTelegram:
		v += 5
	default:
		v -= 40
	}
	if in.Resolution == 1080 {
		v += 10
	}
	if in.To > 0 && total > 0 && in.From <= 1 && float64(in.To) >= total {
		v += 30 // 整季都在里面
	}
	if reVol.MatchString(it.Title) {
		v -= 60 // 分卷，编号不是集数
	}
	if indexKey(p.Groups, in.Group) >= 0 {
		v += 10
	}
	return v
}

// batchFor 找包含某一集的合集。
func (r Result) batchFor(ep float64, wait time.Duration, now time.Time) *Choice {
	for _, b := range r.Batches {
		in := b.Info
		if (in.To == 0 || (ep >= float64(in.From) && ep <= float64(in.To))) && now.Sub(b.Published) >= wait {
			return &Choice{Item: b, Fallback: true, Batch: true}
		}
	}
	return nil
}

// numbering 决定一条线路用的是本季集数还是连续编号（例如第二季从 13 开始）。
func (m *Matcher) numbering(list []source.Item, ended bool) func(float64) (float64, bool) {
	eps := m.Subject.Episodes
	if len(eps) == 0 {
		return func(n float64) (float64, bool) { return n, n > 0 }
	}
	offset, last := eps[0].Sort-eps[0].Ep, 0.0
	for _, e := range eps {
		last = math.Max(last, e.Ep)
	}
	slack := 3.0 // 播出中的番总集数可能还没更新，允许略微超出
	if ended {
		slack = 0
	}
	abs := false
	if offset > 0 {
		for _, it := range list {
			if it.Info.Episode > last {
				abs = true
			}
		}
	}
	return func(n float64) (float64, bool) {
		if abs {
			n -= offset
		}
		return n, n >= 1 && n <= last+slack
	}
}

// fineness 估计画面有多精细：文件越大越精细，但 HEVC、AV1 用更小的文件就能达到同样的画质。
func fineness(it source.Item) float64 {
	k := 1.0
	switch it.Info.Codec {
	case "HEVC":
		k = 1.6
	case "AV1":
		k = 2
	}
	if it.Info.Ten {
		k *= 1.1 // 10bit 的渐变更平滑，压缩效率也高一些
	}
	if it.Size < 20<<20 {
		return 0 // 有的站不写大小
	}
	return float64(it.Size) * k
}

func median(l []float64) float64 {
	if len(l) == 0 {
		return 0
	}
	sort.Float64s(l)
	return l[len(l)/2]
}

func sizeText(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}

func (t *Track) score(first map[float64]time.Time, fine map[float64]float64, p Prefs, now time.Time) {
	in := release.Info{}
	var lags, sizes, rel []float64
	for n, it := range t.Eps {
		in = it.Info
		t.Ten = t.Ten || in.Ten
		if it.Size > 20<<20 {
			sizes = append(sizes, float64(it.Size))
		}
		if f := fineness(it); f > 0 && fine[n] > 0 {
			rel = append(rel, f/fine[n])
		}
		t.Numbers = append(t.Numbers, n)
		lags = append(lags, it.Published.Sub(first[n]).Hours())
	}
	sort.Float64s(t.Numbers)
	sort.Float64s(lags)
	t.LagHours = lags[len(lags)/2]
	t.Size, t.Quality = int64(median(sizes)), math.Min(1, median(rel))

	add := func(v float64, why string) {
		t.Score += v
		if why != "" {
			t.Reasons = append(t.Reasons, why)
		}
	}
	if t.Tier < len(p.Order) {
		add(0, fmt.Sprintf("%s，第 %d 优先", t.TierName, t.Tier+1))
	} else {
		add(0, t.TierName+"，不在优先列表")
	}
	switch {
	case in.CHS && in.SubForm == release.SubSoft:
		add(45, "自带简中，可换样式")
	case in.CHS:
		add(30, "简中"+string(in.SubForm))
	case in.CHT && in.SubForm == release.SubSoft:
		add(20, "自带繁中，可转简体")
	case in.CHT:
		add(5, "繁中内嵌，不能换样式")
	case in.Multi && p.HasTelegram:
		add(18, "多国字幕，缺简中时从 Telegram 补")
	case p.HasTelegram:
		add(12, "无中文字幕，从 Telegram 补")
	default:
		add(-60, "无中文字幕，且 Telegram 未登录")
	}
	switch {
	case t.Resolution == 1080:
		add(20, "")
	case t.Resolution == 2160:
		add(12, "4K")
	case t.Resolution == 720:
		add(-30, "只有 720p")
	}
	if t.TierName == TierFansub {
		// 字幕组各压各的，画质差别大：和同一集里最精细的比，只有一半精细就少一半分。
		what := strings.TrimSpace(t.Codec + map[bool]string{true: " 10bit"}[t.Ten])
		switch {
		case len(rel) == 0:
			add(20, "")
		default:
			v := math.Max(0, 1+math.Log2(t.Quality)/2)
			add(50*v, strings.TrimSpace(fmt.Sprintf("一集约 %s %s", sizeText(t.Size), what)))
			if t.Quality > 0.97 && len(fine) > 0 {
				t.Reasons = append(t.Reasons, "字幕组里画面最精细")
			}
		}
	} else if t.Size > 0 {
		add(0, "一集约 "+sizeText(t.Size))
	}
	if Platform(in.Source) && t.Rank < len(p.Rippers) {
		add(0, fmt.Sprintf("搬运组里排第 %d", t.Rank+1))
	}

	// 只看已经出现 72 小时以上的集：刚播的一集没更新不算缺集。
	var due, have int
	var dueNums []float64
	for n, f := range first {
		if n != math.Trunc(n) || now.Sub(f) < 72*time.Hour {
			continue
		}
		due++
		dueNums = append(dueNums, n)
		if _, ok := t.Eps[n]; ok {
			have++
		}
	}
	sort.Float64s(dueNums)
	t.Eligible = true
	if due > 0 {
		cov := float64(have) / float64(due)
		add(40*cov, fmt.Sprintf("已出 %d 集，有 %d 集", due, have))
		if cov < 0.6 {
			t.Eligible = false
		}
		if len(dueNums) >= 2 {
			missing := 0
			for _, n := range dueNums[len(dueNums)-2:] {
				if _, ok := t.Eps[n]; !ok {
					missing++
				}
			}
			if missing == 2 {
				t.Eligible = false
				t.Reasons = append(t.Reasons, "最近两集没更新，可能已断更")
			}
		}
	}
	if in.SubForm == release.SubUnknown && !in.CHS && !in.CHT && !p.HasTelegram {
		t.Eligible = false
	}

	switch h := t.LagHours; {
	case h < 1:
		add(25, "几乎同步更新")
	case h < 24:
		add(25-h*0.6, fmt.Sprintf("约晚 %.0f 小时", h))
	default:
		add(math.Max(-20, 10-h/6), fmt.Sprintf("约晚 %.1f 天", h/24))
	}
	if i := indexKey(p.Groups, t.Group); i >= 0 && !Platform(in.Source) {
		add(math.Max(5, 24-3*float64(i)), "偏好的字幕组")
	}
}

// Choice 是对某一集的决定。
type Choice struct {
	Item     source.Item
	Track    *Track
	Fallback bool      // 用的是备用源
	WaitTill time.Time // 主源还没出：等到这个时间再用备用源
	Batch    bool
}

// Family 返回和 t 同一个组、同一个来源的所有线路。组偶尔会改编码或字幕标注，不应算断更。
func (r Result) Family(t *Track) []*Track {
	if t == nil {
		return nil
	}
	out := []*Track{t}
	for _, x := range r.Tracks {
		if x != t && zh.Key(x.Group) == zh.Key(t.Group) && x.Source == t.Source && x.Tier == t.Tier && x.Resolution == t.Resolution {
			out = append(out, x)
		}
	}
	return out
}

// Has 查一条线路（含同组的其他版本）有没有某一集。
func (r Result) Has(t *Track, ep float64) (source.Item, bool) {
	for _, x := range r.Family(t) {
		if it, ok := x.Eps[ep]; ok {
			return it, true
		}
	}
	return source.Item{}, false
}

// Dead 判断主源是否已断更：最近两集出现都超过 72 小时，主源却都没有。
func (r Result) Dead(t *Track, now time.Time) bool {
	var due []float64
	for n, f := range r.First {
		if n == math.Trunc(n) && now.Sub(f) >= 72*time.Hour {
			due = append(due, n)
		}
	}
	if len(due) < 2 {
		return false
	}
	sort.Float64s(due)
	for _, n := range due[len(due)-2:] {
		if _, ok := r.Has(t, n); ok {
			return false
		}
	}
	return true
}

// Lockable 判断现在能不能把 t 定为主源。刚开播时要给更好的来源一点时间。
func (r Result) Lockable(t *Track, wait time.Duration, now time.Time) bool {
	if t == nil {
		return false
	}
	var first time.Time
	for _, f := range r.First {
		if first.IsZero() || f.Before(first) {
			first = f
		}
	}
	return !now.Before(first.Add(firstWait(t, wait)))
}

func firstWait(t *Track, wait time.Duration) time.Duration {
	switch {
	case t.Tier != 0 || !Platform(t.Source):
		return wait // 字幕组之间差几个小时很正常，等一等才好比较画质
	case t.Rank == 0:
		return 0 // 来源和组都已经是首选，不用再等
	}
	return min(wait, time.Hour) // 来源已经是最好的，稍等一下排在前面的组
}

// Choose 决定某一集现在该下哪个。没有可下的返回 nil；还在等主源时 WaitTill 有值。
func (r Result) Choose(ep float64, primary *Track, wait time.Duration, now time.Time) *Choice {
	if it, ok := r.Has(primary, ep); ok {
		return &Choice{Item: it, Track: primary}
	}
	first, seen := r.First[ep]
	if !seen {
		return r.batchFor(ep, wait, now) // 没有单集发布，看看合集里有没有
	}
	// 早已完结、又没有一条完整的单集线路：直接下合集，比东拼西凑好。
	if primary == nil && !r.Ended.IsZero() && now.Sub(r.Ended) > 45*24*time.Hour {
		if c := r.batchFor(ep, wait, now); c != nil && c.Item.Info.CHS {
			return c
		}
	}
	for _, t := range r.Tracks {
		it, ok := t.Eps[ep]
		if !ok {
			continue
		}
		w := wait
		if primary == nil {
			w = firstWait(t, wait)
		}
		if till := first.Add(w); now.Before(till) {
			return &Choice{WaitTill: till}
		}
		return &Choice{Item: it, Track: t, Fallback: true}
	}
	return nil
}

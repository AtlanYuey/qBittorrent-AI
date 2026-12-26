package source

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// Query 是找一部番的条件。
type Query struct {
	SubjectID int
	Names     []string        // 番名、别名
	Age       time.Duration   // 多久以内搜过就不用再搜
	Match     func(Item) bool // 从各站的最新发布里挑出这部番的
}

// Status 是一个资源站的近况。
type Status struct {
	OK    time.Time `json:"ok"`    // 上次成功的时间
	Err   string    `json:"err"`   // 现在的问题，正常时为空
	Since time.Time `json:"since"` // 从什么时候开始不正常
	Until time.Time `json:"until"` // 在这之前先不去打扰它
	Count int       `json:"count"` // 最近一次读到几条
	fails int
}

type answer struct {
	at   time.Time
	keys []string
}

type gate struct {
	mu   sync.Mutex
	last time.Time
}

// Hub 像 RSS 阅读器一样轮流读各个资源站，读到的都记在内存里，所有番共用。
// 这样不管追多少番，对每个站的访问次数都差不多。
type Hub struct {
	mu    sync.Mutex
	pool  map[string]*Item // 哈希（没有哈希时是种子地址）→ 发布
	seen  map[string]time.Time
	ans   map[string]answer // 站点+搜索词 → 结果
	st    map[string]*Status
	gates map[string]*gate
	alias map[string]string // 种子地址 → 哈希
	names map[string]string // 标题 → 哈希，认出只给了种子地址的同一个发布
	Gap   time.Duration     // 对同一个站两次访问之间至少隔多久
}

// NewHub 创建。
func NewHub() *Hub {
	return &Hub{pool: map[string]*Item{}, seen: map[string]time.Time{}, ans: map[string]answer{}, st: map[string]*Status{}, gates: map[string]*gate{}, alias: map[string]string{}, names: map[string]string{}, Gap: 1500 * time.Millisecond}
}

// Status 返回各站的近况。
func (h *Hub) Status() map[string]Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]Status{}
	for k, v := range h.st {
		out[k] = *v
	}
	return out
}

func (h *Hub) state(name string) *Status {
	if h.st[name] == nil {
		h.st[name] = &Status{}
	}
	return h.st[name]
}

// ask 访问一次站点：同一个站排队访问；刚出过错的先歇一会儿。
func (h *Hub) ask(ctx context.Context, s Site, term string, force bool, stop func(Item) bool) ([]Item, error) {
	h.mu.Lock()
	host := s.host()
	g := h.gates[host]
	if g == nil {
		g = &gate{}
		h.gates[host] = g
	}
	h.mu.Unlock()

	g.mu.Lock()
	defer g.mu.Unlock()
	h.mu.Lock()
	st := h.state(s.Name)
	rest, why := time.Until(st.Until), st.Err
	h.mu.Unlock()
	if rest > 0 && !force {
		return nil, errors.New(why)
	}
	if d := h.Gap - time.Since(g.last); d > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
		}
	}
	one, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	l, err := s.fetch(one, term, stop)
	g.last = time.Now()
	if ctx.Err() != nil {
		return l, ctx.Err()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err == nil {
		*st = Status{OK: time.Now(), Count: st.Count}
		if term == "" {
			st.Count = len(l)
		}
		return l, nil
	}
	if st.Err == "" {
		st.Since = time.Now()
	}
	st.fails++
	st.Err = err.Error()
	// 出错后隔越来越久再试，不去反复打扰。
	wait := min(time.Minute<<min(st.fails-1, 6), time.Hour)
	var se *netx.StatusError
	if errors.As(err, &se) && (se.Code == 429 || se.Code == 403 || se.Code == 503) {
		wait = min(10*time.Minute<<min(st.fails-1, 4), 2*time.Hour)
		if se.Code == 429 {
			st.Err = "访问次数太多，对方让歇一会儿"
		}
		if se.After > 0 {
			wait = min(max(se.After, time.Minute), 6*time.Hour)
		}
	}
	st.Until = time.Now().Add(wait)
	return l, err
}

func (it Item) key() string {
	if it.Hash != "" {
		return it.Hash
	}
	return it.Torrent
}

// put 记下一条发布。同一个种子会出现在多个站：合并，发布时间取最早的，尽量保留带 tracker 的链接、大小和番剧编号。
func (h *Hub) put(it Item, site string) (key string, fresh bool) {
	name := zh.Key(it.Title)
	if it.Hash == "" {
		if x := h.alias[it.Torrent]; x != "" {
			it.Hash = x
		} else if old := h.pool[h.names[name]]; old != nil && old.Published.Sub(it.Published).Abs() < 72*time.Hour {
			it.Hash = old.Hash // 别的站上有标题一样的，就是同一个
		}
	}
	k := it.key()
	if k == "" {
		return "", false
	}
	h.seen[k] = time.Now()
	if it.Hash != "" {
		h.names[name] = it.Hash
	}
	old := h.pool[k]
	if old == nil {
		it.Site, it.Sites, it.Key = site, []string{site}, name
		it.Info = release.Parse(it.Title)
		h.pool[k] = &it
		return k, true
	}
	if !slices.Contains(old.Sites, site) {
		old.Sites = append(slices.Clip(old.Sites), site)
	}
	if it.Published.Before(old.Published) {
		old.Published = it.Published
	}
	if old.SubjectID == 0 {
		old.SubjectID = it.SubjectID
	}
	if old.Torrent == "" {
		old.Torrent = it.Torrent
	}
	if old.Size <= 1 {
		old.Size = it.Size
	}
	if !strings.Contains(old.Magnet, "&tr=") && strings.Contains(it.Magnet, "&tr=") {
		old.Magnet = it.Magnet
	}
	return k, false
}

func each(sites []Site, f func(Site)) {
	var wg sync.WaitGroup
	for _, s := range sites {
		wg.Add(1)
		go func() { defer wg.Done(); f(s) }()
	}
	wg.Wait()
}

// Latest 把每个站的最新发布都读一遍，返回以前没见过的。
func (h *Hub) Latest(ctx context.Context, sites []Site) []Item {
	var out []Item
	each(sites, func(s Site) {
		// 连续遇到很多已经见过的，后面的就都是旧的了。
		run := 0
		known := func(it Item) bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			old := h.pool[it.key()]
			if old != nil && slices.Contains(old.Sites, s.Name) {
				run++
			} else {
				run = 0
			}
			return run > 40
		}
		l, _ := h.ask(ctx, s, "", false, known)
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, it := range l {
			if k, fresh := h.put(it, s.Name); fresh {
				out = append(out, *h.pool[k])
			}
		}
	})
	h.sweep()
	return out
}

// Find 找一部番的所有发布：先看记下来的，很久没搜过的站再搜一遍。errs 是现在读不到的站。
func (h *Hub) Find(ctx context.Context, q Query, sites []Site) (items []Item, errs map[string]error) {
	errs = map[string]error{}
	want := map[string]bool{}
	var mu sync.Mutex
	each(sites, func(s Site) {
		for _, term := range s.terms(q) {
			key := s.Name + "\n" + term
			h.mu.Lock()
			a, had := h.ans[key]
			h.mu.Unlock()
			if !had || time.Since(a.at) >= q.Age {
				l, err := h.ask(ctx, s, term, false, nil)
				if err != nil {
					mu.Lock()
					errs[s.Name] = err
					mu.Unlock()
				}
				if err == nil || len(l) > 0 {
					h.mu.Lock()
					n := answer{at: time.Now()}
					for _, it := range l {
						if k, _ := h.put(it, s.Name); k != "" {
							n.keys = append(n.keys, k)
						}
					}
					// 以前搜到过的也留着：有的站只给最近几十条。
					for _, k := range a.keys {
						if h.pool[k] != nil && !slices.Contains(n.keys, k) {
							n.keys = append(n.keys, k)
						}
					}
					h.ans[key], a = n, n
					h.mu.Unlock()
				}
			}
			mu.Lock()
			for _, k := range a.keys {
				want[k] = true
			}
			mu.Unlock()
		}
	})
	on := map[string]bool{}
	for _, s := range sites {
		on[s.Name] = true
	}
	usable := func(it *Item) bool { return slices.ContainsFunc(it.Sites, func(s string) bool { return on[s] }) }
	h.mu.Lock()
	for k, it := range h.pool {
		if (want[k] || q.Match != nil && q.Match(*it)) && usable(it) {
			x := *it
			x.Sites = slices.Clone(it.Sites)
			items = append(items, x)
		}
	}
	h.mu.Unlock()
	items = h.hashes(ctx, items, q.Match)
	sort.Slice(items, func(a, b int) bool {
		if !items[a].Published.Equal(items[b].Published) {
			return items[a].Published.Before(items[b].Published)
		}
		return items[a].Hash < items[b].Hash
	})
	return items, errs
}

// hashes 给只有种子地址的发布补上哈希：把种子下载下来算一次。
func (h *Hub) hashes(ctx context.Context, items []Item, match func(Item) bool) []Item {
	n := 0
	have := map[string]bool{}
	for _, it := range items {
		have[it.Hash] = true
	}
	out := items[:0]
	for _, it := range items {
		if it.Hash == "" {
			// 其他站晚一步读到时，可能已经知道它是哪个了。
			h.mu.Lock()
			x := h.names[zh.Key(it.Title)]
			h.mu.Unlock()
			if x != "" && have[x] || n >= 12 || match != nil && !match(it) || ctx.Err() != nil {
				continue
			}
			n++
			b, err := netx.Get(ctx, it.Torrent)
			if err != nil {
				continue
			}
			if x = InfoHash(b); x == "" {
				continue
			}
			h.mu.Lock()
			h.alias[it.Torrent] = x
			delete(h.pool, it.Torrent)
			it.Hash = x
			for _, s := range it.Sites {
				h.put(it, s)
			}
			it = *h.pool[x]
			it.Sites = slices.Clone(it.Sites)
			h.mu.Unlock()
			if have[x] {
				continue // 别的站上也有同一个种子
			}
			have[x] = true
		}
		out = append(out, it)
	}
	return out
}

// sweep 清掉很久没再见到的，免得越积越多。
func (h *Hub) sweep() {
	h.mu.Lock()
	defer h.mu.Unlock()
	keep := map[string]bool{}
	for k, a := range h.ans {
		if time.Since(a.at) > 72*time.Hour {
			delete(h.ans, k)
			continue
		}
		for _, x := range a.keys {
			keep[x] = true
		}
	}
	for k, t := range h.seen {
		if !keep[k] && time.Since(t) > 8*24*time.Hour {
			delete(h.seen, k)
			delete(h.pool, k)
		}
	}
	for k, x := range h.names {
		if h.pool[x] == nil {
			delete(h.names, k)
		}
	}
}

// Test 立刻访问一次某个站，返回读到的条数和最新一条的时间。
func (h *Hub) Test(ctx context.Context, s Site) (n int, newest time.Time, err error) {
	l, err := h.ask(ctx, s, "", true, nil)
	h.mu.Lock()
	for _, it := range l {
		h.put(it, s.Name)
	}
	h.mu.Unlock()
	for _, it := range l {
		if it.Published.After(newest) {
			newest = it.Published
		}
	}
	return len(l), newest, err
}

// InfoHash 从种子文件算出哈希，不是种子文件时返回空。
func InfoHash(b []byte) string {
	if len(b) < 2 || b[0] != 'd' {
		return ""
	}
	for i := 1; i < len(b) && b[i] != 'e'; {
		k := bskip(b, i)
		if k < 0 {
			return ""
		}
		v := bskip(b, k)
		if v < 0 {
			return ""
		}
		if string(b[i:k]) == "4:info" {
			s := sha1.Sum(b[k:v])
			return hex.EncodeToString(s[:])
		}
		i = v
	}
	return ""
}

// bskip 跳过一个 bencode 值，返回它后面的位置；格式不对时返回 -1。
func bskip(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch c := b[i]; {
		case c == 'i':
			for i < len(b) && b[i] != 'e' {
				i++
			}
			i++
		case c == 'd' || c == 'l':
			depth++
			i++
			continue
		case c == 'e':
			depth--
			i++
		case c >= '0' && c <= '9':
			n := 0
			for i < len(b) && b[i] >= '0' && b[i] <= '9' && n < 1<<30 {
				n = n*10 + int(b[i]-'0')
				i++
			}
			if i >= len(b) || b[i] != ':' || i+1+n > len(b) {
				return -1
			}
			i += 1 + n
		default:
			return -1
		}
		if depth <= 0 {
			if depth < 0 || i > len(b) {
				return -1
			}
			return i
		}
	}
	return -1
}

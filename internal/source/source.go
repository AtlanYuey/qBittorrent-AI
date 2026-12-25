// Package source 从各资源站查询发布列表。
package source

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
)

// Item 是一条发布。
type Item struct {
	Hash      string       `json:"hash"`
	Title     string       `json:"title"`
	Site      string       `json:"site"`
	Page      string       `json:"page"`
	Magnet    string       `json:"-"`
	Torrent   string       `json:"-"` // .torrent 地址
	Size      int64        `json:"size"`
	Published time.Time    `json:"published"`
	SubjectID int          `json:"subjectId"`
	Info      release.Info `json:"info"`
}

// Query 是一次查询。
type Query struct {
	SubjectID int
	Names     []string // 番名、别名
}

// Sites 是可启用的站点。
var Sites = []string{"AnimeGarden", "蜜柑计划", "Nyaa", "AniBT"}

// 站点只给出裸磁力链接时补上的公共 tracker，加快找到做种者的速度。
var trackers = []string{
	"http://nyaa.tracker.wf:7777/announce",
	"http://open.acgtracker.com:1096/announce",
	"http://t.nyaatracker.com:80/announce",
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://open.stealth.si:80/announce",
	"udp://exodus.desync.com:6969/announce",
	"udp://tracker.torrent.eu.org:451/announce",
	"http://tracker.acgnx.se/announce",
}

// Link 返回交给 qBittorrent 的磁力链接。
func (it Item) Link() string {
	m := it.Magnet
	if m == "" {
		m = "magnet:?xt=urn:btih:" + it.Hash
	}
	if !strings.Contains(m, "&tr=") {
		m += "&dn=" + url.QueryEscape(it.Title)
		for _, t := range trackers {
			m += "&tr=" + url.QueryEscape(t)
		}
	}
	return m
}

var reHash = regexp.MustCompile(`(?i)btih:([0-9a-z]{32,40})`)
var reHex40 = regexp.MustCompile(`(?i)\b([0-9a-f]{40})\b`)

// HashOf 从磁力链接或地址里取 40 位十六进制哈希。
func HashOf(s string) string {
	if m := reHash.FindStringSubmatch(s); m != nil {
		h := m[1]
		if len(h) == 32 {
			b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h))
			if err != nil {
				return ""
			}
			return hex.EncodeToString(b)
		}
		if len(h) == 40 {
			return strings.ToLower(h)
		}
	}
	if m := reHex40.FindStringSubmatch(s); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// Fetch 并发查询启用的站点，按哈希去重。只要有一个站点成功就返回结果，errs 是失败站点的原因。
func Fetch(ctx context.Context, q Query, enabled func(string) bool) (items []Item, errs map[string]error) {
	type res struct {
		site string
		list []Item
		err  error
	}
	fns := map[string]func(context.Context, Query) ([]Item, error){
		"AnimeGarden": animeGarden, "蜜柑计划": mikan, "Nyaa": nyaa, "AniBT": anibt,
	}
	ch := make(chan res, len(Sites))
	var wg sync.WaitGroup
	for _, s := range Sites {
		if !enabled(s) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := fns[s](ctx, q)
			ch <- res{s, l, err}
		}()
	}
	wg.Wait()
	close(ch)
	errs = map[string]error{}
	got := map[string][]Item{}
	for r := range ch {
		if r.err != nil {
			errs[r.site] = r.err
		}
		got[r.site] = r.list
	}
	// 同一个种子会出现在多个站点：合并，发布时间取最早的，尽量保留带 tracker 的链接和番剧编号。
	idx := map[string]int{}
	for _, s := range Sites {
		for _, it := range got[s] {
			if it.Hash == "" {
				continue
			}
			i, ok := idx[it.Hash]
			if !ok {
				it.Info = release.Parse(it.Title)
				idx[it.Hash] = len(items)
				items = append(items, it)
				continue
			}
			old := &items[i]
			if it.Published.Before(old.Published) {
				old.Published = it.Published
			}
			if old.SubjectID == 0 {
				old.SubjectID = it.SubjectID
			}
			if old.Torrent == "" {
				old.Torrent = it.Torrent
			}
			if !strings.Contains(old.Magnet, "&tr=") && strings.Contains(it.Magnet, "&tr=") {
				old.Magnet = it.Magnet
			}
		}
	}
	sort.Slice(items, func(a, b int) bool { return items[a].Published.Before(items[b].Published) })
	return items, errs
}

// ---- AnimeGarden ----

var agBase = "https://api.animes.garden/resources"

// SetAnimeGarden 更换接口地址，测试用。
func SetAnimeGarden(u string) { agBase = u }

type agResp struct {
	Resources []struct {
		Provider  string    `json:"provider"`
		Title     string    `json:"title"`
		Href      string    `json:"href"`
		Magnet    string    `json:"magnet"`
		Size      int64     `json:"size"`
		CreatedAt time.Time `json:"createdAt"`
		SubjectID int       `json:"subjectId"`
	} `json:"resources"`
	Pagination struct {
		Complete bool `json:"complete"`
	} `json:"pagination"`
}

func agPages(ctx context.Context, params url.Values, maxPages int) ([]Item, error) {
	var out []Item
	params.Set("pageSize", "100")
	for p := 1; p <= maxPages; p++ {
		params.Set("page", strconv.Itoa(p))
		var r agResp
		if err := netx.GetJSON(ctx, agBase+"?"+params.Encode(), &r); err != nil {
			return out, err
		}
		for _, x := range r.Resources {
			out = append(out, Item{Hash: HashOf(x.Magnet), Title: x.Title, Site: "AnimeGarden", Page: x.Href,
				Magnet: x.Magnet, Size: x.Size, Published: x.CreatedAt, SubjectID: x.SubjectID})
		}
		if r.Pagination.Complete || len(r.Resources) < 100 {
			break
		}
	}
	return out, nil
}

func animeGarden(ctx context.Context, q Query) ([]Item, error) {
	var out []Item
	var firstErr error
	if q.SubjectID > 0 {
		l, err := agPages(ctx, url.Values{"subject": {strconv.Itoa(q.SubjectID)}}, 6)
		out, firstErr = append(out, l...), err
	}
	// 站点没有关联番剧编号的条目，用名字再搜一遍。
	for i, n := range q.Names {
		if i >= 2 {
			break
		}
		l, err := agPages(ctx, url.Values{"search": {n}}, 3)
		out = append(out, l...)
		if firstErr == nil {
			firstErr = err
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	return out, firstErr
}

// ---- RSS 类站点 ----

type rss struct {
	Items []struct {
		Title     string `xml:"title"`
		Link      string `xml:"link"`
		GUID      string `xml:"guid"`
		PubDate   string `xml:"pubDate"`
		InfoHash  string `xml:"infoHash"`
		Size      string `xml:"size"`
		BgmID     int    `xml:"bgmId"` // AniBT 直接给出 Bangumi 编号
		Enclosure struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
		Torrent struct {
			PubDate string `xml:"pubDate"`
			Link    string `xml:"link"`
			Length  int64  `xml:"contentLength"`
			Magnet  string `xml:"magnetURI"`
			Hash    string `xml:"infoHash"`
			Hash2   string `xml:"infohash"`
		} `xml:"torrent"`
	} `xml:"channel>item"`
}

var cst = time.FixedZone("CST", 8*3600)

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, l := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339Nano, "Mon, 2 Jan 2006 15:04:05 -0700"} {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	for _, l := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(l, s, cst); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseSize(s string) int64 {
	f := strings.Fields(s)
	if len(f) != 2 {
		return 0
	}
	n, _ := strconv.ParseFloat(f[0], 64)
	mul := map[string]float64{"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40}[f[1]]
	return int64(n * mul)
}

func parseRSS(b []byte, site string) ([]Item, error) {
	var r rss
	if err := xml.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s 返回的内容不是 RSS：%w", site, err)
	}
	var out []Item
	for _, x := range r.Items {
		it := Item{Title: strings.TrimSpace(x.Title), Site: site, Size: x.Enclosure.Length, Page: x.Link, SubjectID: x.BgmID}
		if it.Size <= 1 {
			it.Size = max(x.Torrent.Length, parseSize(x.Size))
		}
		it.Published = parseTime(x.PubDate)
		if it.Published.IsZero() {
			it.Published = parseTime(x.Torrent.PubDate)
		}
		for _, s := range []string{x.InfoHash, x.Torrent.Hash, x.Torrent.Hash2, x.Torrent.Magnet, x.Enclosure.URL, x.Link, x.GUID} {
			if it.Hash == "" {
				it.Hash = HashOf(s)
			}
			if strings.HasPrefix(s, "magnet:") && it.Magnet == "" {
				it.Magnet = s
			}
			if strings.HasSuffix(s, ".torrent") && it.Torrent == "" {
				it.Torrent = s
			}
		}
		if strings.HasPrefix(x.GUID, "http") {
			it.Page = x.GUID
		}
		if it.Published.IsZero() {
			it.Published = time.Now()
		}
		out = append(out, it)
	}
	return out, nil
}

func rssSearch(ctx context.Context, site, tmpl string, names []string) ([]Item, error) {
	var out []Item
	var first error
	for i, n := range names {
		if i >= 2 {
			break
		}
		b, err := netx.Get(ctx, fmt.Sprintf(tmpl, url.QueryEscape(n)))
		if err == nil {
			var l []Item
			if l, err = parseRSS(b, site); err == nil {
				out = append(out, l...)
				continue
			}
		}
		if first == nil {
			first = err
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	return nil, first
}

func mikan(ctx context.Context, q Query) ([]Item, error) {
	return rssSearch(ctx, "蜜柑计划", "https://mikanani.me/RSS/Search?searchstr=%s", q.Names)
}

// Nyaa 上以罗马音为主，把含拉丁字母的名字排前面。
func nyaa(ctx context.Context, q Query) ([]Item, error) {
	return rssSearch(ctx, "Nyaa", "https://nyaa.si/?page=rss&c=1_0&f=0&q=%s", latinFirst(q.Names))
}

func anibt(ctx context.Context, q Query) ([]Item, error) {
	return rssSearch(ctx, "AniBT", "https://anibt.net/rss/magnets.xml?q=%s", q.Names)
}

var reLatin = regexp.MustCompile(`[A-Za-z]{4,}`)

func latinFirst(names []string) []string {
	var a, b []string
	for _, n := range names {
		if reLatin.MatchString(n) {
			a = append(a, n)
		} else {
			b = append(b, n)
		}
	}
	return append(a, b...)
}

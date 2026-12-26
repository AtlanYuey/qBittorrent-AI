package source

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// Site 是一个资源站。
type Site struct {
	Name   string
	Home   string
	Latest string // 最新发布的 RSS
	Search string // 按名字搜索的 RSS，{q} 是番名；空表示只能看最新发布
	Custom bool   // 用户自己添加的
	kind   string // 空表示普通 RSS
	latin  bool   // 站上以罗马音为主，先搜含拉丁字母的名字
}

const (
	kindGarden = "animegarden"
	kindMoe    = "moe"
)

// Builtin 是内置的资源站。
var Builtin = []Site{
	{Name: "AnimeGarden", Home: "https://animes.garden/", kind: kindGarden, Latest: "https://api.animes.garden/resources", Search: "https://api.animes.garden/resources"},
	{Name: "蜜柑计划", Home: "https://mikanani.me/", Latest: "https://mikanani.me/RSS/Classic", Search: "https://mikanani.me/RSS/Search?searchstr={q}"},
	{Name: "Nyaa", Home: "https://nyaa.si/", Latest: "https://nyaa.si/?page=rss&c=1_0&f=0", Search: "https://nyaa.si/?page=rss&c=1_0&f=0&q={q}", latin: true},
	{Name: "AniBT", Home: "https://anibt.net/", Latest: "https://anibt.net/rss/magnets.xml", Search: "https://anibt.net/rss/magnets.xml?q={q}"},
	{Name: "動漫花園", Home: "https://share.dmhy.org/", Latest: "https://share.dmhy.org/topics/rss/sort_id/2/rss.xml", Search: "https://share.dmhy.org/topics/rss/rss.xml?keyword={q}"},
	{Name: "ACG.RIP", Home: "https://acg.rip/", Latest: "https://acg.rip/1.xml", Search: "https://acg.rip/.xml?term={q}"},
	// ouo.si 现在转到 ACG.RIP 上黒ネズミたち的专页。
	{Name: "黒ネズミたち专页", Home: "https://ouo.si/", Latest: "https://acg.rip/user/5570.xml", Search: "https://acg.rip/user/5570.xml?term={q}"},
	{Name: "萌番组", Home: "https://bangumi.moe/", kind: kindMoe, Latest: "https://bangumi.moe/api/torrent/latest", Search: "https://bangumi.moe/api/v2/torrent/search"},
	{Name: "末日動漫", Home: "https://share.acgnx.se/", Latest: "https://share.acgnx.se/rss-sort-1.xml", Search: "https://share.acgnx.se/rss.xml?keyword={q}"},
	{Name: "MioBT", Home: "https://www.miobt.com/", Latest: "https://www.miobt.com/rss-1.xml", Search: "https://www.miobt.com/rss-{q}.xml"},
	{Name: "漫猫动漫", Home: "https://www.comicat.org/", Latest: "https://www.comicat.org/rss-1.xml", Search: "https://www.comicat.org/rss-{q}.xml"},
}

// Custom 把用户填的地址变成一个资源站。地址里有 {q} 时可以按番名搜索。
func Custom(name, u string) Site {
	s := Site{Name: name, Home: u, Latest: u, Custom: true}
	if strings.Contains(u, "{q}") {
		s.Search, s.Latest = u, strings.ReplaceAll(u, "{q}", "")
	}
	if x, err := url.Parse(s.Latest); err == nil {
		s.Home = x.Scheme + "://" + x.Host + "/"
	}
	return s
}

func (s Site) host() string {
	u, err := url.Parse(s.Latest)
	if err != nil {
		return s.Name
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// label 用地址给自己添加的站起个能分清的名字，例如“nyaa.si · 用户名”。
func (s Site) label() string {
	u, err := url.Parse(s.Latest)
	if err != nil {
		return s.host()
	}
	for _, k := range []string{"u", "user", "q", "keyword", "searchstr", "term"} {
		if v := strings.TrimSpace(u.Query().Get(k)); v != "" && len([]rune(v)) <= 24 {
			return s.host() + " · " + v
		}
	}
	var last string
	for _, p := range strings.Split(u.Path, "/") {
		p = strings.TrimSuffix(strings.TrimSuffix(p, ".xml"), ".rss")
		if l := strings.ToLower(p); l != "" && l != "rss" && l != "feed" && l != "index" && l != "latest" && len([]rune(p)) <= 24 {
			last = p
		}
	}
	if last == "" {
		return s.host()
	}
	return s.host() + " · " + last
}

const bySubject = "\x00subject:" // 搜索词的特殊写法：按 Bangumi 编号查

// terms 是在这个站上找一部番要搜的词。
func (s Site) terms(q Query) []string {
	if s.Search == "" {
		return nil
	}
	names := q.Names
	if s.latin {
		names = latinFirst(names)
	}
	out := slices.Clone(names[:min(len(names), 2)])
	if s.kind == kindGarden && q.SubjectID > 0 {
		out = append([]string{bySubject + strconv.Itoa(q.SubjectID)}, out...)
	}
	return out
}

// fetch 读一次。term 为空时读最新发布；stop 返回 true 时不再往下读。
func (s Site) fetch(ctx context.Context, term string, stop func(Item) bool) ([]Item, error) {
	switch s.kind {
	case kindGarden:
		return s.garden(ctx, term)
	case kindMoe:
		return s.moe(ctx, term)
	}
	u := s.Latest
	if term != "" {
		u = strings.ReplaceAll(s.Search, "{q}", url.QueryEscape(term))
		if !strings.Contains(s.Search, "?") { // 番名写在路径里
			u = strings.ReplaceAll(s.Search, "{q}", url.PathEscape(strings.NewReplacer("/", " ", "\\", " ").Replace(term)))
		}
	}
	body, err := netx.Open(ctx, u)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	_, l, err := readRSS(body, s.Name, stop)
	return l, err
}

// ---- AnimeGarden ----

func (s Site) garden(ctx context.Context, term string) ([]Item, error) {
	p, pages := url.Values{"pageSize": {"100"}}, 1
	if id, ok := strings.CutPrefix(term, bySubject); ok {
		p.Set("subject", id)
		pages = 6
	} else if term != "" {
		p.Set("search", term)
		pages = 3
	}
	var out []Item
	for i := 1; i <= pages; i++ {
		p.Set("page", strconv.Itoa(i))
		var r struct {
			Resources []struct {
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
		if err := netx.OpenJSON(ctx, s.Latest+"?"+p.Encode(), &r); err != nil {
			if len(out) > 0 {
				err = nil // 前几页已经读到，够用了
			}
			return out, err
		}
		for _, x := range r.Resources {
			out = append(out, Item{Hash: HashOf(x.Magnet), Title: x.Title, Page: x.Href, Magnet: x.Magnet, Size: x.Size, Published: x.CreatedAt, SubjectID: x.SubjectID})
		}
		if r.Pagination.Complete || len(r.Resources) < 100 {
			break
		}
	}
	return out, nil
}

// ---- 萌番组：RSS 里没有种子哈希，用它自己的接口 ----

func (s Site) moe(ctx context.Context, term string) ([]Item, error) {
	var r struct {
		Torrents []struct {
			ID      string    `json:"_id"`
			Title   string    `json:"title"`
			Magnet  string    `json:"magnet"`
			Hash    string    `json:"infoHash"`
			Size    string    `json:"size"`
			Publish time.Time `json:"publish_time"`
		} `json:"torrents"`
	}
	var err error
	if term == "" {
		err = netx.OpenJSON(ctx, s.Latest, &r)
	} else {
		err = netx.PostJSON(ctx, s.Search, nil, map[string]any{"query": term, "p": 1}, &r)
	}
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, x := range r.Torrents {
		h := HashOf(x.Magnet)
		if h == "" {
			h = HashOf(x.Hash)
		}
		out = append(out, Item{Hash: h, Title: x.Title, Page: "https://bangumi.moe/torrent/" + x.ID, Magnet: x.Magnet, Size: parseSize(x.Size), Published: x.Publish})
	}
	return out, nil
}

// ---- RSS ----

type rssItem struct {
	Title     string `xml:"title"`
	Link      string `xml:"link"`
	GUID      string `xml:"guid"`
	PubDate   string `xml:"pubDate"`
	InfoHash  string `xml:"infoHash"`
	Size      string `xml:"size"`
	Length    int64  `xml:"contentLength"`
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
	mul := map[string]float64{"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12}[f[1]]
	return int64(n * mul)
}

var errNotRSS = errors.New("返回的内容不是 RSS")

// readRSS 边下边读，stop 返回 true 就停下，不用读完整份。title 是这份 RSS 的名称。
func readRSS(r io.Reader, site string, stop func(Item) bool) (title string, out []Item, err error) {
	d := xml.NewDecoder(io.LimitReader(r, 64<<20))
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	ok := false
	for {
		t, err := d.Token()
		if err != nil {
			if !ok {
				return "", nil, fmt.Errorf("%s %w", site, errNotRSS)
			}
			if err != io.EOF && len(out) == 0 {
				return title, nil, fmt.Errorf("%s 的 RSS 没有读完整：%w", site, err)
			}
			return title, out, nil // 读到一半断了，已经读到的照样能用
		}
		e, is := t.(xml.StartElement)
		if !is {
			continue
		}
		switch e.Name.Local {
		case "rss", "RDF", "channel":
			ok = true
			continue
		case "html", "feed":
			if !ok {
				return "", nil, fmt.Errorf("%s %w", site, errNotRSS)
			}
		case "title":
			if ok && title == "" {
				_ = d.DecodeElement(&title, &e)
				title = strings.TrimSpace(title)
			}
			continue
		case "item":
			var x rssItem
			if err := d.DecodeElement(&x, &e); err != nil {
				continue
			}
			it := x.item()
			if it.Title == "" {
				continue
			}
			if stop != nil && stop(it) {
				return title, out, nil
			}
			out = append(out, it)
		}
	}
}

func (x rssItem) item() Item {
	it := Item{Title: strings.TrimSpace(x.Title), Size: x.Enclosure.Length, Page: x.Link, SubjectID: x.BgmID}
	if it.Size <= 1 {
		it.Size = max(x.Torrent.Length, x.Length, parseSize(x.Size))
	}
	it.Published = parseTime(x.PubDate)
	if it.Published.IsZero() {
		it.Published = parseTime(x.Torrent.PubDate)
	}
	for _, s := range []string{x.InfoHash, x.Torrent.Hash, x.Torrent.Hash2, x.Torrent.Magnet, x.Enclosure.URL, x.Link, x.GUID} {
		s = strings.TrimSpace(s)
		if it.Hash == "" {
			it.Hash = HashOf(s)
		}
		if strings.HasPrefix(s, "magnet:") && it.Magnet == "" {
			it.Magnet = s
		}
		if p, _, _ := strings.Cut(s, "?"); strings.HasPrefix(s, "http") && strings.HasSuffix(p, ".torrent") && it.Torrent == "" {
			it.Torrent = s
		}
	}
	if it.Hash == "" && it.Torrent == "" && strings.HasPrefix(x.Enclosure.URL, "http") {
		it.Torrent = x.Enclosure.URL
	}
	if strings.HasPrefix(x.GUID, "http") {
		it.Page = x.GUID
	}
	if it.Published.IsZero() {
		it.Published = time.Now()
	}
	return it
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

var reFeedLink = regexp.MustCompile(`(?is)<link\b[^>]*type=["\']application/(?:rss|atom)\+xml["\'][^>]*>`)
var reHref = regexp.MustCompile(`(?i)href=["\']([^"\']+)["\']`)

// Probe 检查用户填的地址。填的是网站首页时，自动找出它的 RSS。
func Probe(ctx context.Context, raw string) (Site, []Item, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return Site{}, nil, errors.New("地址不对，请填网站首页或 RSS 的完整地址")
	}
	for _, b := range Builtin {
		h := func(s string) string { x, _ := url.Parse(s); return strings.TrimPrefix(x.Host, "www.") }
		if at := strings.TrimPrefix(u.Host, "www."); len(strings.Trim(u.Path, "/")) == 0 && (at == h(b.Home) || at == strings.TrimPrefix(h(b.Home), "share.")) {
			return b, nil, fmt.Errorf("“%s”已经内置了，不用再添加", b.Name)
		}
	}
	try := func(at string) (Site, []Item, error) {
		s := Custom("", at)
		body, err := netx.Open(ctx, s.Latest)
		if err != nil {
			return s, nil, err
		}
		defer body.Close()
		title, l, err := readRSS(body, s.host(), nil)
		if err == nil && len(l) == 0 {
			err = errors.New("能打开，但里面没有内容")
		}
		if err == nil && !slices.ContainsFunc(l, func(it Item) bool { return it.Hash != "" || it.Torrent != "" }) {
			err = errors.New("这份 RSS 里没有种子或磁力链接，用不了")
		}
		if s.Name = title; s.Name == "" || len([]rune(s.Name)) > 24 {
			s.Name = s.label()
		}
		return s, l, err
	}
	s, l, err := try(raw)
	if err == nil || strings.Contains(raw, "{q}") {
		return s, l, err
	}
	// 不是 RSS：看看网页里有没有写 RSS 地址，再试几个常见的位置。
	var list []string
	if b, e := netx.Get(ctx, raw); e == nil {
		for _, m := range reFeedLink.FindAllString(string(b), 6) {
			if h := reHref.FindStringSubmatch(m); h != nil {
				if x, e := u.Parse(strings.ReplaceAll(h[1], "&amp;", "&")); e == nil {
					list = append(list, x.String())
				}
			}
		}
	}
	for _, p := range []string{"/rss.xml", "/rss", "/feed", "/feed.xml", "/.xml", "/rss/latest", "/index.xml"} {
		if x, e := u.Parse(p); e == nil {
			list = append(list, x.String())
		}
	}
	for i, x := range slices.Compact(list) {
		if i >= 10 || ctx.Err() != nil {
			break
		}
		if s, l, e := try(x); e == nil {
			return s, l, nil
		}
	}
	return s, nil, fmt.Errorf("没有找到能用的 RSS（%v）。可以在那个网站上找到 RSS 按钮，把它的地址复制过来", err)
}

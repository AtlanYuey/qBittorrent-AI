package tg

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// Name 是从字幕文件名里读出的信息，例如 “CHS_FX戰士久留美 12_Crunchyroll.ass”。
type Name struct {
	Lang     string // chs、cht、空
	Title    string
	Platform string
	Season   int
	Episode  float64 // -1 表示没有
	Ext      string
}

var (
	reLang = regexp.MustCompile(`(?i)^\s*[\[【(]?(CHS|CHT|简体?|簡體?|繁体?|繁體?)[\]】)]?[\s_\-]+`)
	reTail = regexp.MustCompile(`(?i)[\s_.\-]+(zh-?Hans|zh-?CN|chs|sc|简体中文|简体|简中|zh-?Hant|zh-?TW|zh-?HK|cht|tc|繁體中文|繁体中文|繁體|繁体|繁中)$`)
	reEpi  = regexp.MustCompile(`(?i)(?:第\s*(\d+(?:\.\d+)?)\s*[话話集回]|\bEP?\s*(\d+(?:\.\d+)?)|\bS\d+E(\d+)|(?:^|[\s\-])(\d+(?:\.\d+)?))(?:v\d)?\s*$`)
)

// ParseName 解析字幕频道里的文件名。
func ParseName(file string) Name {
	n := Name{Episode: -1, Ext: strings.ToLower(path.Ext(file))}
	s := strings.TrimSuffix(file, path.Ext(file))
	lang := func(x string) string {
		x = strings.ToLower(x)
		if strings.HasPrefix(x, "chs") || strings.HasPrefix(x, "简") || strings.HasPrefix(x, "簡") || x == "sc" ||
			strings.HasPrefix(x, "zh-hans") || strings.HasPrefix(x, "zhhans") || strings.HasSuffix(x, "cn") {
			return "chs"
		}
		return "cht"
	}
	if m := reLang.FindStringSubmatch(s); m != nil {
		n.Lang = lang(m[1])
		s = s[len(m[0]):]
	} else if m := reTail.FindStringSubmatch(s); m != nil {
		n.Lang = lang(m[1])
		s = s[:len(s)-len(m[0])]
	}
	// 最后一个下划线后面是平台名。
	if i := strings.LastIndex(s, "_"); i > 0 {
		if p := strings.TrimSpace(s[i+1:]); p != "" && !reEpi.MatchString(p) {
			n.Platform, s = p, s[:i]
		}
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "_", " "))
	if m := reEpi.FindStringSubmatchIndex(s); m != nil {
		for i := 2; i+1 < len(m); i += 2 {
			if m[i] >= 0 {
				n.Episode, _ = strconv.ParseFloat(s[m[i]:m[i+1]], 64)
			}
		}
		s = strings.TrimSpace(s[:m[0]])
	}
	n.Season = release.SeasonOf(s)
	n.Title = s
	return n
}

var reSeasonWord = regexp.MustCompile(`(?i)\s*(\bS\d{1,2}\b|第\s*[一二三四五六七八九十\d]+\s*[季期]|\bSeason\s*\d+)\s*`)

// TitleKey 去掉季数后的归一化番名。
func TitleKey(s string) string { return zh.Key(reSeasonWord.ReplaceAllString(s, " ")) }

// Want 描述要找的字幕。
type Want struct {
	Names   []string // 番名和别名
	Season  int
	Episode float64
	Sort    float64 // 连续编号
}

// Match 判断文件是不是要找的那一集。
func (w Want) Match(n Name) bool {
	if n.Ext != ".ass" && n.Ext != ".ssa" && n.Ext != ".srt" {
		return false
	}
	switch n.Episode {
	case w.Episode:
	case w.Sort:
		if w.Sort == 0 {
			return false
		}
	default:
		return false
	}
	if n.Season > 0 && n.Season != max(w.Season, 1) {
		return false
	}
	if n.Season == 0 && w.Season > 1 && n.Episode == w.Episode && w.Sort != w.Episode {
		// 文件名没写季数、集数又和第一季重号：只有连续编号才算数。
		return false
	}
	return w.TitleOK(n.Title)
}

// TitleOK 比较番名。
func (w Want) TitleOK(title string) bool {
	k := TitleKey(title)
	if len([]rune(k)) < 2 {
		return false
	}
	for _, x := range w.Names {
		a := TitleKey(x)
		if a == "" {
			continue
		}
		if a == k {
			return true
		}
		// 允许一方带副标题，但前缀要够长，避免同系列外传误中。
		ra, rk := []rune(a), []rune(k)
		if len(ra) >= 5 && len(rk) >= 5 && (strings.HasPrefix(a, k) || strings.HasPrefix(k, a)) {
			return true
		}
	}
	return false
}

var platformOf = map[string][]string{
	"CR":       {"crunchyroll"},
	"B-Global": {"bilibili", "bglobal", "bstation", "bg"},
	"Baha":     {"baha", "动画疯", "巴哈姆特"},
	"Netflix":  {"netflix"}, "Disney+": {"disney"}, "Amazon": {"amazon"}, "iQIYI": {"iqiyi"}, "Viu": {"viu"},
}

// Rank 给候选字幕打分，越大越优先：同一片源时间轴一定对得上，其次是带样式的 ASS。
func Rank(n Name, videoSource string) int {
	s := 0
	p := zh.Key(n.Platform)
	for _, x := range platformOf[videoSource] {
		if strings.Contains(p, x) {
			s += 100
		}
	}
	if n.Ext == ".ass" || n.Ext == ".ssa" {
		s += 30
	}
	if n.Lang == "chs" {
		s += 20
	}
	for i, x := range []string{"crunchyroll", "bilibili", "netflix", "iqiyi", "viu", "catchplay", "myvideo", "mewatch", "amazon", "disney", "youtube"} {
		if strings.Contains(p, x) {
			s += 12 - i
		}
	}
	return s
}

// StripSeason 去掉番名里的季数。
func StripSeason(s string) string { return strings.TrimSpace(reSeasonWord.ReplaceAllString(s, " ")) }

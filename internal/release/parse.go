// Package release 解析各发布组五花八门的种子标题。
package release

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// SubForm 是字幕在视频里的形式。
type SubForm string

const (
	SubSoft    SubForm = "内封" // 独立字幕轨，可以提取
	SubHard    SubForm = "内嵌" // 烧录在画面里
	SubUnknown SubForm = ""   // 标题没写
)

// Info 是从标题里读出来的信息。
type Info struct {
	Group      string  `json:"group"`
	Source     string  `json:"source"` // CR、B-Global、Baha……，未标明时为空
	Resolution int     `json:"resolution"`
	Codec      string  `json:"codec"`
	Ten        bool    `json:"ten"` // 10bit
	Container  string  `json:"container"`
	SubForm    SubForm `json:"subForm"`
	CHS        bool    `json:"chs"`
	CHT        bool    `json:"cht"`
	Multi      bool    `json:"multi"` // 多国字幕
	Dub        bool    `json:"dub"`   // 外语配音版
	TVRaw      bool    `json:"tvRaw"` // 电视录制生肉
	Season     int     `json:"season"`
	Episode    float64 `json:"episode"` // -1 表示没有
	Version    int     `json:"version"`
	Batch      bool    `json:"batch"`
	From       int     `json:"from"`
	To         int     `json:"to"`
}

func rx(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + s) }

var (
	reLeadGroup = regexp.MustCompile(`^\s*[\[【]([^\]】]+)[\]】]`)
	reTailGroup = regexp.MustCompile(`-([A-Za-z][A-Za-z0-9]{2,})(?:\s*\(.*\))?\s*(?:\[.*\])?\s*$`)
	reExt       = rx(`\.(mkv|mp4|ts|avi)\s*$`)

	reSxE    = rx(`\bS(\d{1,2})\s*E(\d{1,4}(?:\.\d)?)(?:v(\d))?(?:\s*-\s*E?(\d{1,4}))?\b`)
	reRange  = rx(`(?:^|[\s\[【(第])(\d{1,3})\s*[-~～]\s*(\d{1,3})\s*(?:END|FIN|合集|全|完|[话話集])*\s*(?:[\]】)\s]|$)`)
	reTotal  = rx(`(?:全|共)\s*(\d{1,3})\s*[话話集]`)
	reDi     = rx(`第\s*(\d{1,4}(?:\.\d)?)\s*[话話集回]`)
	reDash   = rx(`\s[-–]\s*(\d{1,4}(?:\.\d)?)(?:v(\d))?\s*(?:END|FIN)?(?:[\s\[【(]|$)`)
	reBox    = rx(`[\[【](\d{1,4}(?:\.\d)?)(?:v(\d))?\s*(?:END|FIN|完)?[\]】]`)
	reEP     = rx(`\bEP?\s?(\d{1,4}(?:\.\d)?)(?:v(\d))?\b`)
	reSeason = rx(`\bS(\d{1,2})\b|\bSeason\s*(\d{1,2})\b|\b(\d)(?:st|nd|rd|th)\s+Season\b|第\s*([一二三四五六七八九十\d]+)\s*[季期]`)
	reBatch  = rx(`\bbatch\b|合集|\bcomplete\b|全集`)

	reRes = rx(`(\d{3,4})\s*[xX×]\s*(\d{3,4})|\b(2160|1080|720|576|540|480)\s*[pi]?\b|\b(4k)\b`)

	reAVC  = rx(`\b(avc|x264|h\.?\s?264)\b`)
	reHEVC = rx(`\b(hevc|x265|h\.?\s?265)\b`)
	reAV1  = rx(`\bav1\b`)

	reTen = rx(`10[\s-]*bits?\b|\bhi10p?\b|\bma10p?\b`)

	reTracks = rx(`\b(?:srt|ass)\s*[x×]\s*(\d)\b`) // SRTx2：内封两条字幕，按惯例是简体和繁体
	reMonth  = rx(`^\s*(?:20\d\d年)?\d{1,2}\s*月(?:新?番)?\s*$`)
	reBare   = rx(`\s(\d{2,3})\s*(?:END|FIN|[（(]\s*(?:完结|完結|完|END)\s*[)）])?\s*(?:[\[【]|$)`)

	reDub = rx(`english[\s-]*dub|\bdubbed\b|国语配音|粤语|中配|泰語版|泰语版`)
	reTV  = rx(`\b(BS\d*|AT-?X|MX|TVRip|HDTV|NHK\w*|MPEG2|BS-TBS|CX|TBS|EX)\b|TV\s+\d{3,4}p`)

	reHard = rx(`内嵌|內嵌|内挂|硬字幕|hard\s?sub`)
	reSoft = rx(`内封|內封|内挂|外挂|外掛|软字幕|soft\s?sub`)
	reCHS  = rx(`简|簡|\bCHS\b|\bGB\b|\bSC\b|zh-?Hans|\bGB_?JP\b|CHS_|_CHS`)
	reCHT  = rx(`繁|\bCHT\b|\bBIG5\b|\bTC\b|zh-?Hant|CHT_|_CHT`)
	// “簡” 是繁体写法的“简”，指的仍是简体字幕。

	reMulti = rx(`multi(ple)?[\s-]*sub|多国字幕|多國字幕|multi-?subs?`)
)

var sources = []struct {
	name string
	re   *regexp.Regexp
}{
	{"B-Global", rx(`\bB-?Global\b|\bBGlobal\b|\bBiliIntl\b|\bBstation\b|\bBILI\b`)},
	{"Baha", rx(`\bBaha(mut)?\b|动画疯|動畫瘋`)},
	{"CR", rx(`\bCR\b|Crunchyroll`)},
	{"ABEMA", rx(`\bABEMA\b`)},
	{"Netflix", rx(`\bNF\b|Netflix`)},
	{"Disney+", rx(`\bDSNP\b|Disney`)},
	{"Amazon", rx(`\bAMZN\b|\bAmazon\b`)},
	{"ADN", rx(`\bADN\b`)},
	{"HIDIVE", rx(`\bHIDI(VE)?\b`)},
	{"iQIYI", rx(`\biQIYI\b|\bIQ\b`)},
	{"Viu", rx(`\bViu\b`)},
	{"BDRip", rx(`\bBD-?Rip\b|\bBlu-?ray\b|\bBDMV\b`)},
}

// 标题里不写来源，但已知固定使用某个来源的发布组。
var groupSource = map[string]string{
	"subsplease": "CR", "erairaws": "CR", "nixraws": "CR", "ani": "Baha",
}

// 同一个组的不同写法。种子标题写“黒ネズミたち”，文件名写“Dynamis One”。
var sameGroup = map[string]string{"dynamisone": "黒ネズミたち"}

func atof(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }
func atoi(s string) int     { n, _ := strconv.Atoi(s); return n }

// CNNum 解析 “第二季” 里的数字。
func CNNum(s string) int {
	if n := atoi(s); n > 0 {
		return n
	}
	d := map[rune]int{'一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	total := 0
	for _, r := range s {
		if r == '十' {
			if total == 0 {
				total = 1
			}
			total *= 10
		} else {
			total += d[r]
		}
	}
	return total
}

// SeasonOf 从番名或标题里读季数，没有写时返回 0。
func SeasonOf(s string) int {
	m := reSeason.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	for _, g := range m[1:] {
		if g != "" {
			return CNNum(g)
		}
	}
	return 0
}

func plausibleEp(n float64) bool {
	switch n {
	case 264, 265, 480, 540, 576, 720, 1080, 1920, 2160:
		return false
	}
	return n < 1900 || n > 2100
}

// Parse 解析标题。
func Parse(title string) Info {
	in := Info{Episode: -1, Version: 1}
	t := strings.TrimSpace(title)
	if m := reExt.FindStringSubmatch(t); m != nil {
		in.Container = strings.ToUpper(m[1])
		t = strings.TrimSpace(t[:len(t)-len(m[0])])
	}
	rest := t
	if m := reLeadGroup.FindStringSubmatch(t); m != nil {
		in.Group = strings.TrimSpace(m[1])
		rest = t[len(m[0]):]
		if reMonth.MatchString(in.Group) {
			in.Group = "" // “【10月】番名”，不是组名
		} else if x := sameGroup[zh.Key(in.Group)]; x != "" {
			in.Group = x
		}
	} else if m := reTailGroup.FindStringSubmatch(t); m != nil {
		in.Group = m[1]
	}

	in.Season = SeasonOf(rest)
	in.parseEpisode(rest)

	for _, m := range reRes.FindAllStringSubmatch(rest, -1) {
		h := 0
		switch {
		case m[2] != "":
			h = atoi(m[2])
		case m[3] != "":
			h = atoi(m[3])
		case m[4] != "":
			h = 2160
		}
		if h > in.Resolution {
			in.Resolution = h
		}
	}
	switch {
	case reHEVC.MatchString(rest):
		in.Codec = "HEVC"
	case reAV1.MatchString(rest):
		in.Codec = "AV1"
	case reAVC.MatchString(rest):
		in.Codec = "AVC"
	}
	in.Ten = reTen.MatchString(rest)
	if in.Container == "" {
		up := strings.ToUpper(rest)
		if strings.Contains(up, "MKV") {
			in.Container = "MKV"
		} else if strings.Contains(up, "MP4") {
			in.Container = "MP4"
		}
	}
	for _, s := range sources {
		if s.re.MatchString(rest) {
			in.Source = s.name
			break
		}
	}
	if in.Source == "" {
		in.Source = groupSource[zh.Key(in.Group)]
	}
	in.Dub = reDub.MatchString(rest) && !rx(`dual[\s-]*audio`).MatchString(rest)
	in.TVRaw = reTV.MatchString(rest) && in.Source == ""
	in.Multi = reMulti.MatchString(rest)
	in.CHS = reCHS.MatchString(rest)
	in.CHT = reCHT.MatchString(rest)
	if m := reTracks.FindStringSubmatch(rest); m != nil {
		in.SubForm = SubSoft
		if !in.CHS && !in.CHT {
			in.CHS, in.CHT = true, atoi(m[1]) > 1
		}
		return in
	}
	switch {
	case reHard.MatchString(rest):
		in.SubForm = SubHard
	case reSoft.MatchString(rest), in.Multi:
		in.SubForm = SubSoft
	case in.Source == "Baha":
		// 动画疯的字幕烧录在画面里，只有繁体。
		in.SubForm, in.CHT = SubHard, true
	case (in.CHS || in.CHT) && in.Container == "MP4":
		in.SubForm = SubHard
	}
	return in
}

func (in *Info) parseEpisode(s string) {
	set := func(ep, ver string) bool {
		n := atof(ep)
		if !plausibleEp(n) {
			return false
		}
		in.Episode = n
		if v := atoi(ver); v > 0 {
			in.Version = v
		}
		return true
	}
	if m := reSxE.FindStringSubmatch(s); m != nil {
		in.Season = atoi(m[1])
		if m[4] != "" {
			in.Batch, in.From, in.To = true, int(atof(m[2])), atoi(m[4])
			return
		}
		if set(m[2], m[3]) {
			return
		}
	}
	for _, m := range reRange.FindAllStringSubmatch(s, -1) {
		a, b := atoi(m[1]), atoi(m[2])
		if b > a && b-a < 200 && plausibleEp(float64(b)) {
			in.Batch, in.From, in.To = true, a, b
			return
		}
	}
	if m := reTotal.FindStringSubmatch(s); m != nil {
		in.Batch, in.From, in.To = true, 1, atoi(m[1])
		return
	}
	if reBatch.MatchString(s) {
		in.Batch = true
		return
	}
	if m := reDi.FindStringSubmatch(s); m != nil && set(m[1], "") {
		return
	}
	// 取最后一个 “ - 12”，避免番名里自带的横线数字。
	if ms := reDash.FindAllStringSubmatch(s, -1); ms != nil {
		m := ms[len(ms)-1]
		if set(m[1], m[2]) {
			return
		}
	}
	for _, m := range reBox.FindAllStringSubmatch(s, -1) {
		if set(m[1], m[2]) {
			return
		}
	}
	if m := reEP.FindStringSubmatch(s); m != nil && set(m[1], m[2]) {
		return
	}
	if m := reBare.FindStringSubmatch(s); m != nil && set(m[1], "") {
		return
	}
	// 只写了 S01、没有集数：整季包。
	if rx(`\bS\d{1,2}\b`).MatchString(s) {
		in.Batch = true
	}
}

// SubLabel 是给人看的字幕说明。
func (in Info) SubLabel() string {
	lang := ""
	switch {
	case in.CHS && in.CHT:
		lang = "简繁"
	case in.CHS:
		lang = "简中"
	case in.CHT:
		lang = "繁中"
	case in.Multi:
		lang = "多国"
	}
	if lang == "" && in.SubForm == SubUnknown {
		return "无中文字幕标记"
	}
	return lang + string(in.SubForm)
}

// EpisodeFromFile 从视频文件名里读集数（合集里逐个文件用）。
func EpisodeFromFile(name string) float64 {
	in := Info{Episode: -1}
	name = reExt.ReplaceAllString(name, "")
	if m := reLeadGroup.FindString(name); m != "" {
		name = name[len(m):]
	}
	in.parseEpisode(name)
	return in.Episode
}

var reNameEnd = rx(`\s[-–]\s*\d|\s*\bS\d{1,2}\s*E\d|\s*\bS\d{1,2}\b|[\[【(（]|第\s*\d+|\s\d{2,3}\s*$`)

// LatinNames 从标题里取出罗马音或英文番名，例如
// “[Nix-Raws] FX战士久留美 / FX Senshi Kurumi-chan S01E12 [CR…]” → “FX Senshi Kurumi-chan”。
func LatinNames(title string) []string {
	s := title
	for {
		m := reLeadGroup.FindString(s)
		if m == "" {
			break
		}
		s = strings.TrimSpace(s[len(m):])
	}
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '／' || r == '|' }) {
		if m := reNameEnd.FindStringIndex(p); m != nil {
			p = p[:m[0]]
		}
		p = strings.TrimSpace(p)
		letters := 0
		ok := true
		for _, r := range p {
			switch {
			case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
				letters++
			case r > 0x2E80: // 含中日文
				ok = false
			}
		}
		if ok && letters >= 8 && strings.Contains(p, " ") {
			out = append(out, p)
		}
	}
	return out
}

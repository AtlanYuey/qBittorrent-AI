// Package ass 读写 ASS / SRT 字幕，套用统一样式、平移和校准时间轴。
package ass

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"

	"github.com/AtlanYuey/qBittorrent-AI/internal/mkv"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// File 是一份字幕。
type File struct {
	Info   []KV
	Styles []Style
	Events []Event
	Extra  string // [Fonts]、[Graphics] 等原样保留
}

// KV 是 Script Info 里的一行；Key 为空时 Value 是注释。
type KV struct{ Key, Value string }

// Style 是一个样式。
type Style struct {
	Name, Font                         string
	Size                               float64
	Primary, Secondary, Outline, Back  string
	Bold, Italic, Underline, StrikeOut string
	ScaleX, ScaleY, Spacing, Angle     float64
	BorderStyle                        string
	OutlineW, ShadowW                  float64
	Alignment                          int
	MarginL, MarginR, MarginV          float64
	Encoding                           string
}

// Event 是一行字幕。
type Event struct {
	Comment                   bool
	Layer                     int
	Start, End                time.Duration
	Style, Name               string
	MarginL, MarginR, MarginV float64
	Effect, Text              string
}

var styleFormat = "Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding"
var eventFormat = "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text"

func num(s string) float64 { f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return f }

func fmtNum(f float64) string {
	return strconv.FormatFloat(float64(int64(f*100+sign(f)*0.5))/100, 'f', -1, 64)
}

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

// Decode 自动识别 UTF-8、UTF-16、GB18030、Big5。
func Decode(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return string(b[3:])
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		le := b[0] == 0xFF
		b = b[2:]
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			if le {
				u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
			} else {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			}
		}
		return string(utf16.Decode(u))
	case utf8.Valid(b):
		return string(b)
	}
	gb, e1 := simplifiedchinese.GB18030.NewDecoder().Bytes(b)
	b5, e2 := traditionalchinese.Big5.NewDecoder().Bytes(b)
	bad := func(x []byte, err error) int {
		if err != nil {
			return 1 << 30
		}
		n := 0
		for _, r := range string(x) {
			if r == utf8.RuneError || (r >= 0xE000 && r <= 0xF8FF) || (r > 0x9FFF && r < 0xF900) {
				n++
			}
		}
		return n
	}
	if bad(b5, e2) < bad(gb, e1) {
		return string(b5)
	}
	return string(gb)
}

// Parse 识别 ASS / SSA / SRT。
func Parse(b []byte) (*File, error) {
	s := strings.ReplaceAll(Decode(b), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if strings.Contains(s, "[Events]") || strings.Contains(s, "[Script Info]") {
		f := parseASS(s)
		if len(f.Events) == 0 {
			return nil, errors.New("字幕里没有内容")
		}
		return f, nil
	}
	return parseSRT(s)
}

func parseASS(s string) *File {
	f := &File{}
	section := ""
	var sf, ef []string
	var extra strings.Builder
	fields := func(line string) []string {
		p := strings.Split(line, ",")
		for i := range p {
			p[i] = strings.ToLower(strings.TrimSpace(p[i]))
		}
		return p
	}
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section = strings.ToLower(t)
			switch section {
			case "[script info]", "[v4+ styles]", "[v4 styles]", "[events]", "[aegisub project garbage]", "[aegisub extradata]":
			default:
				extra.WriteString("\n" + t + "\n")
			}
			continue
		}
		if t == "" {
			continue
		}
		key, val, ok := strings.Cut(t, ":")
		switch section {
		case "[script info]":
			if strings.HasPrefix(t, ";") || !ok {
				continue
			}
			f.Info = append(f.Info, KV{strings.TrimSpace(key), strings.TrimSpace(val)})
		case "[v4+ styles]", "[v4 styles]":
			if key == "Format" {
				sf = fields(val)
			} else if key == "Style" {
				f.Styles = append(f.Styles, parseStyle(sf, val, section == "[v4 styles]"))
			}
		case "[events]":
			if key == "Format" {
				ef = fields(val)
			} else if key == "Dialogue" || key == "Comment" {
				if e, ok := parseEvent(ef, strings.TrimPrefix(val, " ")); ok {
					e.Comment = key == "Comment"
					f.Events = append(f.Events, e)
				}
			}
		case "[aegisub project garbage]", "[aegisub extradata]":
		default:
			extra.WriteString(line + "\n")
		}
	}
	f.Extra = extra.String()
	return f
}

func parseStyle(format []string, val string, v4 bool) Style {
	if len(format) == 0 {
		format = strings.Split(strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(styleFormat, "Format: "), " ", "")), ",")
	}
	p := strings.SplitN(val, ",", len(format))
	st := Style{ScaleX: 100, ScaleY: 100, BorderStyle: "1", Alignment: 2, Encoding: "1", Secondary: "&H000000FF", Underline: "0", StrikeOut: "0"}
	for i, k := range format {
		if i >= len(p) {
			break
		}
		v := strings.TrimSpace(p[i])
		switch k {
		case "name":
			st.Name = strings.TrimPrefix(v, "*")
		case "fontname":
			st.Font = v
		case "fontsize":
			st.Size = num(v)
		case "primarycolour":
			st.Primary = v
		case "secondarycolour":
			st.Secondary = v
		case "outlinecolour", "tertiarycolour":
			st.Outline = v
		case "backcolour":
			st.Back = v
		case "bold":
			st.Bold = v
		case "italic":
			st.Italic = v
		case "underline":
			st.Underline = v
		case "strikeout":
			st.StrikeOut = v
		case "scalex":
			st.ScaleX = num(v)
		case "scaley":
			st.ScaleY = num(v)
		case "spacing":
			st.Spacing = num(v)
		case "angle":
			st.Angle = num(v)
		case "borderstyle":
			st.BorderStyle = v
		case "outline":
			st.OutlineW = num(v)
		case "shadow":
			st.ShadowW = num(v)
		case "alignment":
			st.Alignment = int(num(v))
			if v4 { // SSA 的对齐编号不同
				if a, ok := map[int]int{1: 1, 2: 2, 3: 3, 5: 7, 6: 8, 7: 9, 9: 4, 10: 5, 11: 6}[st.Alignment]; ok {
					st.Alignment = a
				}
			}
		case "marginl":
			st.MarginL = num(v)
		case "marginr":
			st.MarginR = num(v)
		case "marginv":
			st.MarginV = num(v)
		case "encoding":
			st.Encoding = v
		}
	}
	return st
}

func parseEvent(format []string, val string) (Event, bool) {
	if len(format) == 0 {
		format = []string{"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}
	}
	p := strings.SplitN(val, ",", len(format))
	if len(p) < len(format) {
		return Event{}, false
	}
	var e Event
	for i, k := range format {
		v := p[i]
		if k != "text" {
			v = strings.TrimSpace(v)
		}
		switch k {
		case "layer":
			e.Layer = int(num(v))
		case "start":
			e.Start = parseTime(v)
		case "end":
			e.End = parseTime(v)
		case "style":
			e.Style = strings.TrimPrefix(v, "*")
		case "name", "actor":
			e.Name = v
		case "marginl":
			e.MarginL = num(v)
		case "marginr":
			e.MarginR = num(v)
		case "marginv":
			e.MarginV = num(v)
		case "effect":
			e.Effect = v
		case "text":
			e.Text = v
		}
	}
	return e, true
}

func parseTime(s string) time.Duration {
	p := strings.Split(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), ":")
	var sec float64
	for _, x := range p {
		sec = sec*60 + num(x)
	}
	return time.Duration(sec*1000+0.5) * time.Millisecond
}

func fmtTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	cs := (d + 5*time.Millisecond) / (10 * time.Millisecond)
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

var (
	reSRTTime = regexp.MustCompile(`(\d+:\d+:\d+[,.]\d+)\s*-->\s*(\d+:\d+:\d+[,.]\d+)`)
	reTag     = regexp.MustCompile(`(?i)</?(font|c|v|ruby|rt|span)[^>]*>`)
)

func parseSRT(s string) (*File, error) {
	f := &File{Info: []KV{{"ScriptType", "v4.00+"}, {"WrapStyle", "0"}, {"PlayResX", "1920"}, {"PlayResY", "1080"}},
		Styles: []Style{{Name: "Default", Font: "Arial", Size: 80, Primary: "&H00FFFFFF", Secondary: "&H000000FF", Outline: "&H00000000", Back: "&H00000000",
			Bold: "0", Italic: "0", Underline: "0", StrikeOut: "0", ScaleX: 100, ScaleY: 100, BorderStyle: "1", OutlineW: 3, Alignment: 2, MarginL: 30, MarginR: 30, MarginV: 30, Encoding: "1"}}}
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		m := reSRTTime.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		var text []string
		for i++; i < len(lines); i++ {
			if reSRTTime.MatchString(lines[i]) {
				// 有的 SRT 缺空行：上一行是序号，去掉。
				if n := len(text); n > 0 && isNumber(text[n-1]) {
					text = text[:n-1]
				}
				i--
				break
			}
			if strings.TrimSpace(lines[i]) == "" {
				break
			}
			text = append(text, strings.TrimSpace(lines[i]))
		}
		if len(text) == 0 {
			continue
		}
		t := srtMarkup(strings.Join(text, `\N`))
		if strings.TrimSpace(plain(t)) == "" {
			continue
		}
		f.Events = append(f.Events, Event{Start: parseTime(m[1]), End: parseTime(m[2]), Style: "Default", Text: t})
	}
	if len(f.Events) == 0 {
		return nil, errors.New("字幕里没有内容")
	}
	return f, nil
}

func isNumber(s string) bool { _, err := strconv.Atoi(strings.TrimSpace(s)); return err == nil }

func srtMarkup(t string) string {
	t = reTag.ReplaceAllString(t, "")
	r := strings.NewReplacer("<i>", `{\i1}`, "</i>", `{\i0}`, "<b>", `{\b1}`, "</b>", `{\b0}`, "<u>", `{\u1}`, "</u>", `{\u0}`, "<I>", `{\i1}`, "</I>", `{\i0}`)
	return strings.ReplaceAll(html.UnescapeString(r.Replace(t)), "\n", `\N`)
}

// FromMKV 把 MKV 里的字幕轨转成字幕文件。
func FromMKV(t mkv.Track) (*File, error) {
	if !t.IsASS() {
		f, _ := parseSRT("1\n00:00:00,000 --> 00:00:01,000\nx\n")
		f.Events = nil
		for _, c := range t.Cues {
			txt := srtMarkup(strings.ReplaceAll(strings.TrimSpace(strings.ReplaceAll(c.Text, "\r", "")), "\n", `\N`))
			if txt != "" {
				f.Events = append(f.Events, Event{Start: c.Start, End: c.End, Style: "Default", Text: txt})
			}
		}
		if len(f.Events) == 0 {
			return nil, errors.New("字幕轨是空的")
		}
		return f, nil
	}
	f := parseASS(strings.ReplaceAll(t.Header, "\r\n", "\n"))
	f.Events = nil
	for _, c := range t.Cues {
		p := strings.SplitN(c.Text, ",", 9) // ReadOrder,Layer,Style,Name,ML,MR,MV,Effect,Text
		if len(p) < 9 {
			continue
		}
		f.Events = append(f.Events, Event{Layer: int(num(p[1])), Start: c.Start, End: c.End, Style: strings.TrimPrefix(p[2], "*"), Name: p[3],
			MarginL: num(p[4]), MarginR: num(p[5]), MarginV: num(p[6]), Effect: p[7], Text: strings.ReplaceAll(strings.TrimRight(p[8], "\r\n"), "\n", `\N`)})
	}
	if len(f.Events) == 0 {
		return nil, errors.New("字幕轨是空的")
	}
	return f, nil
}

func (f *File) get(key string) string {
	for _, kv := range f.Info {
		if strings.EqualFold(kv.Key, key) {
			return kv.Value
		}
	}
	return ""
}

func (f *File) set(key, val string) {
	for i := range f.Info {
		if strings.EqualFold(f.Info[i].Key, key) {
			f.Info[i].Value = val
			return
		}
	}
	f.Info = append(f.Info, KV{key, val})
}

func (f *File) del(key string) {
	out := f.Info[:0]
	for _, kv := range f.Info {
		if !strings.EqualFold(kv.Key, key) {
			out = append(out, kv)
		}
	}
	f.Info = out
}

// Bytes 输出带 BOM 的 UTF-8 ASS。
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff[Script Info]\r\n; 由 AY-Anime 处理\r\n")
	if f.get("ScriptType") == "" {
		f.set("ScriptType", "v4.00+")
	}
	for _, kv := range f.Info {
		v := kv.Value
		if strings.EqualFold(kv.Key, "ScriptType") {
			v = "v4.00+"
		}
		fmt.Fprintf(&b, "%s: %s\r\n", kv.Key, v)
	}
	b.WriteString("\r\n[V4+ Styles]\r\n" + styleFormat + "\r\n")
	for _, s := range f.Styles {
		fmt.Fprintf(&b, "Style: %s\r\n", strings.Join([]string{s.Name, s.Font, fmtNum(s.Size), s.Primary, s.Secondary, s.Outline, s.Back,
			s.Bold, s.Italic, s.Underline, s.StrikeOut, fmtNum(s.ScaleX), fmtNum(s.ScaleY), fmtNum(s.Spacing), fmtNum(s.Angle), s.BorderStyle,
			fmtNum(s.OutlineW), fmtNum(s.ShadowW), strconv.Itoa(s.Alignment), fmtInt(s.MarginL), fmtInt(s.MarginR), fmtInt(s.MarginV), s.Encoding}, ","))
	}
	b.WriteString("\r\n[Events]\r\n" + eventFormat + "\r\n")
	for _, e := range f.Events {
		k := "Dialogue"
		if e.Comment {
			k = "Comment"
		}
		fmt.Fprintf(&b, "%s: %d,%s,%s,%s,%s,%s,%s,%s,%s,%s\r\n", k, e.Layer, fmtTime(e.Start), fmtTime(e.End), e.Style, e.Name,
			fmtInt(e.MarginL), fmtInt(e.MarginR), fmtInt(e.MarginV), e.Effect, e.Text)
	}
	if f.Extra != "" {
		b.WriteString(strings.ReplaceAll(f.Extra, "\n", "\r\n"))
	}
	return b.Bytes()
}

func fmtInt(f float64) string { return strconv.Itoa(int(f + 0.5)) }

var reBraces = regexp.MustCompile(`\{[^}]*\}`)

func plain(t string) string {
	t = reBraces.ReplaceAllString(t, "")
	return strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ").Replace(t)
}

// Script 判断字幕语言："chs"、"cht" 或 ""。
func (f *File) Script() string {
	var b strings.Builder
	for _, e := range f.Events {
		if !e.Comment && !drawing(e.Text) {
			b.WriteString(plain(e.Text))
		}
	}
	return zh.Script(b.String())
}

// Simplify 把繁体对白转成简体，不动花括号里的特效标签。
func (f *File) Simplify() {
	for i := range f.Events {
		e := &f.Events[i]
		if drawing(e.Text) {
			continue
		}
		var b strings.Builder
		last := 0
		for _, m := range reBraces.FindAllStringIndex(e.Text, -1) {
			b.WriteString(zh.SubtitleToSimplified(e.Text[last:m[0]]))
			b.WriteString(e.Text[m[0]:m[1]])
			last = m[1]
		}
		b.WriteString(zh.SubtitleToSimplified(e.Text[last:]))
		e.Text = b.String()
	}
}

// Shift 整体平移时间轴。
func (f *File) Shift(d time.Duration) {
	for i := range f.Events {
		f.Events[i].Start += d
		f.Events[i].End += d
	}
}

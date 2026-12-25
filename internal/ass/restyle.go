package ass

import (
	"regexp"
	"strconv"
	"strings"
)

// Look 是对白的目标样式，默认值来自用户的 Aegisub 脚本 “Auto AtlanYuey Mod”。
type Look struct {
	ResX    int     `json:"resX"`
	ResY    int     `json:"resY"`
	Font    string  `json:"font"`
	Size    float64 `json:"size"`
	Outline float64 `json:"outline"`
	Shadow  float64 `json:"shadow"`
	MarginH float64 `json:"marginH"`
	MarginV float64 `json:"marginV"`
}

// DefaultLook 与脚本 6.0 版的数值一致。
func DefaultLook() Look {
	return Look{ResX: 3840, ResY: 2160, Font: "AtlanYuey Sans R SC SemiBold", Size: 185, Outline: 6, Shadow: 0, MarginH: 60, MarginV: 60}
}

var (
	// 带这些标签的是屏幕字 / 特效字：位置和大小都是配合画面排好的。
	reSignTag   = regexp.MustCompile(`\\(pos|move|org|i?clip|p[1-9]|fr[xyz]?-?[\d.]|fa[xy]-?[\d.]|k[fot]?\d|K\d|t\()`)
	reSignStyle = regexp.MustCompile(`(?i)sign|title|screen|typeset|caption|staff|标题|標題|屏幕|屏字|画面字|注释|註釋`)
	reDraw      = regexp.MustCompile(`\\p[1-9]`)
	// 对白里会盖过目标样式的标签。
	reLookTag = regexp.MustCompile(`\\(fn[^\\}]*|fs[-+]?\d[\d.]*|fsp-?[\d.]+|[xy]?bord[\d.]+|[xy]?shad-?[\d.]+)`)

	rePair    = regexp.MustCompile(`\\(pos|org)\(\s*([-\d.]+)\s*,\s*([-\d.]+)\s*\)`)
	reMove    = regexp.MustCompile(`\\move\(([^)]*)\)`)
	reClip    = regexp.MustCompile(`\\(i?clip)\(([^)]*)\)`)
	reScaleY  = regexp.MustCompile(`\\(fs|bord|ybord|shad|yshad|blur|pbo)([-+]?\d[\d.]*)`)
	reScaleX  = regexp.MustCompile(`\\(fsp|xbord|xshad)([-+]?\d[\d.]*)`)
	reBlocks  = regexp.MustCompile(`\{[^}]*\}|[^{]+`)
	reNumber  = regexp.MustCompile(`-?\d+(?:\.\d+)?`)
	reEmptyBr = regexp.MustCompile(`\{\s*\}`)
)

func drawing(t string) bool { return reDraw.MatchString(t) }

func isSign(e Event) bool {
	if e.Effect != "" || reSignStyle.MatchString(e.Style) {
		return true
	}
	for _, b := range reBraces.FindAllString(e.Text, -1) {
		if reSignTag.MatchString(b) {
			return true
		}
	}
	return false
}

// Restyle 把对白改成目标样式；屏幕字和特效字保持原样，只按画布比例缩放，位置不变。
// 返回对白和屏幕字的行数。
func (f *File) Restyle(l Look) (dialogue, signs int) {
	px, py := num(f.get("PlayResX")), num(f.get("PlayResY"))
	switch { // 缺省值与 libass 一致
	case px <= 0 && py <= 0:
		px, py = 384, 288
	case px <= 0:
		px = py * 4 / 3
		if py == 1024 {
			px = 1280
		}
	case py <= 0:
		py = px * 3 / 4
		if px == 1280 {
			py = 1024
		}
	}
	sx, sy := float64(l.ResX)/px, float64(l.ResY)/py
	f.set("PlayResX", strconv.Itoa(l.ResX))
	f.set("PlayResY", strconv.Itoa(l.ResY))
	f.set("ScaledBorderAndShadow", "yes")
	f.del("LayoutResX")
	f.del("LayoutResY")

	// 先把全部样式按比例缩放。
	idx := map[string]int{}
	for i := range f.Styles {
		s := &f.Styles[i]
		s.Size *= sy
		s.OutlineW *= sy
		s.ShadowW *= sy
		s.Spacing *= sx
		s.MarginL *= sx
		s.MarginR *= sx
		s.MarginV *= sy
		idx[s.Name] = i
	}
	usedBySign, usedByDialogue := map[string]bool{}, map[string]bool{}
	for i := range f.Events {
		e := &f.Events[i]
		if _, ok := idx[e.Style]; !ok {
			// 引用了不存在的样式，播放器会用 Default。
			if _, ok := idx["Default"]; !ok {
				f.Styles = append(f.Styles, Style{Name: "Default", Font: l.Font, Size: l.Size, Primary: "&H00FFFFFF", Secondary: "&H000000FF", Outline: "&H00000000", Back: "&H00000000",
					Bold: "0", Italic: "0", Underline: "0", StrikeOut: "0", ScaleX: 100, ScaleY: 100, BorderStyle: "1", Alignment: 2, Encoding: "1"})
				idx["Default"] = len(f.Styles) - 1
			}
			e.Style = "Default"
		}
		e.MarginL *= sx
		e.MarginR *= sx
		e.MarginV *= sy
		if isSign(*e) {
			usedBySign[e.Style] = true
			e.Text = scaleText(e.Text, sx, sy)
			if !e.Comment {
				signs++
			}
			continue
		}
		usedByDialogue[e.Style] = true
		e.Text = reBraces.ReplaceAllStringFunc(e.Text, func(b string) string { return reLookTag.ReplaceAllString(b, "") })
		e.Text = reEmptyBr.ReplaceAllString(e.Text, "")
		if !e.Comment {
			dialogue++
		}
	}
	// 同一个样式既用于对白又用于屏幕字时，给屏幕字复制一份原样式。
	for name := range usedBySign {
		if !usedByDialogue[name] {
			continue
		}
		c := f.Styles[idx[name]]
		c.Name = name + "-画面字"
		f.Styles = append(f.Styles, c)
		for i := range f.Events {
			if f.Events[i].Style == name && isSign(f.Events[i]) {
				f.Events[i].Style = c.Name
			}
		}
	}
	for name := range usedByDialogue {
		s := &f.Styles[idx[name]]
		s.Font, s.Size, s.OutlineW, s.ShadowW = l.Font, l.Size, l.Outline, l.Shadow
		s.MarginL, s.MarginR, s.MarginV = l.MarginH, l.MarginH, l.MarginV
	}
	return
}

func scaleList(s string, sx, sy float64) string {
	i := 0
	return reNumber.ReplaceAllStringFunc(s, func(n string) string {
		k := sx
		if i%2 == 1 {
			k = sy
		}
		i++
		return fmtNum(num(n) * k)
	})
}

func scaleText(t string, sx, sy float64) string {
	inDraw := false
	return reBlocks.ReplaceAllStringFunc(t, func(b string) string {
		if !strings.HasPrefix(b, "{") {
			if inDraw {
				return scaleList(b, sx, sy)
			}
			return b
		}
		if m := regexp.MustCompile(`\\p(\d+)`).FindAllStringSubmatch(b, -1); m != nil {
			inDraw = m[len(m)-1][1] != "0"
		}
		b = rePair.ReplaceAllStringFunc(b, func(s string) string {
			m := rePair.FindStringSubmatch(s)
			return `\` + m[1] + "(" + fmtNum(num(m[2])*sx) + "," + fmtNum(num(m[3])*sy) + ")"
		})
		b = reMove.ReplaceAllStringFunc(b, func(s string) string {
			p := strings.Split(reMove.FindStringSubmatch(s)[1], ",")
			for i := range p {
				if i < 4 {
					k := sx
					if i%2 == 1 {
						k = sy
					}
					p[i] = fmtNum(num(p[i]) * k)
				}
			}
			return `\move(` + strings.Join(p, ",") + ")"
		})
		b = reClip.ReplaceAllStringFunc(b, func(s string) string {
			m := reClip.FindStringSubmatch(s)
			arg := m[2]
			if !strings.Contains(arg, "m") {
				return `\` + m[1] + "(" + scaleList(arg, sx, sy) + ")"
			}
			pre := ""
			if a, rest, ok := strings.Cut(arg, ","); ok { // \clip(比例,绘图)
				pre, arg = a+",", rest
			}
			return `\` + m[1] + "(" + pre + scaleList(arg, sx, sy) + ")"
		})
		b = reScaleY.ReplaceAllStringFunc(b, func(s string) string {
			m := reScaleY.FindStringSubmatch(s)
			return `\` + m[1] + fmtNum(num(m[2])*sy)
		})
		return reScaleX.ReplaceAllStringFunc(b, func(s string) string {
			m := reScaleX.FindStringSubmatch(s)
			return `\` + m[1] + fmtNum(num(m[2])*sx)
		})
	})
}

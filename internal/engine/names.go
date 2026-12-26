package engine

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// Season 返回所属的季度：12 月底开播的算次年 1 月番。
func Season(t time.Time) (year, month int) {
	year = t.Year()
	switch m := int(t.Month()); {
	case m == 12:
		return year + 1, 1
	case m <= 2:
		return year, 1
	case m <= 5:
		return year, 4
	case m <= 8:
		return year, 7
	default:
		return year, 10
	}
}

var winBad = strings.NewReplacer(`\`, "＼", "/", "／", ":", "：", "*", "＊", "?", "？", `"`, "”", "<", "＜", ">", "＞", "|", "｜")

// SafeName 把 Windows 不允许的字符换成全角。
func SafeName(s string) string {
	s = winBad.Replace(s)
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, s)
	s = strings.TrimRight(strings.TrimSpace(s), ". ")
	if s == "" {
		return "未命名"
	}
	// CON、NUL 等是 Windows 保留名。
	switch base, _, _ := strings.Cut(strings.ToUpper(s), "."); base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		s = "_" + s
	}
	if r := []rune(s); len(r) > 120 {
		s = strings.TrimRight(string(r[:120]), ". ")
	}
	return s
}

// ShowDir 按模板算出保存目录（相对根目录）。
func ShowDir(tmpl string, s bangumi.Subject, name string, now time.Time) string {
	t := s.Start()
	if t.IsZero() {
		t = now
	}
	y, m := Season(t)
	r := strings.NewReplacer("{year}", strconv.Itoa(y), "{month}", fmt.Sprintf("%02d", m), "{title}", "\x00")
	var parts []string
	for _, p := range strings.FieldsFunc(r.Replace(tmpl), func(r rune) bool { return r == '/' || r == '\\' }) {
		parts = append(parts, SafeName(strings.ReplaceAll(p, "\x00", name)))
	}
	return filepath.Join(parts...)
}

// EpRanges 把一组集数写成区间：1、2、3、7 → 01-03、07。
func EpRanges(eps []float64) string {
	eps = slices.Clone(eps)
	slices.Sort(eps)
	var out []string
	for i := 0; i < len(eps); {
		j := i
		for j+1 < len(eps) && eps[j+1] == eps[j]+1 {
			j++
		}
		if j > i {
			out = append(out, EpLabel(eps[i])+"-"+EpLabel(eps[j]))
		} else {
			out = append(out, EpLabel(eps[i]))
		}
		i = j + 1
	}
	return strings.Join(out, "、")
}

// EpLabel 把集数写成两位数：1 → 01，12.5 → 12.5。
func EpLabel(n float64) string {
	if n == math.Trunc(n) {
		return fmt.Sprintf("%02d", int(n))
	}
	w, f, _ := strings.Cut(strconv.FormatFloat(n, 'f', -1, 64), ".")
	if len(w) < 2 {
		w = "0" + w
	}
	return w + "." + f
}

// EpKey 是集数在状态文件里的键。
func EpKey(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

// FileBase 按模板算出文件名（不含扩展名）。
func FileBase(tmpl, name string, season int, ep float64) string {
	return SafeName(strings.NewReplacer("{title}", name, "{season}", fmt.Sprintf("%02d", max(season, 1)), "{ep}", EpLabel(ep)).Replace(tmpl))
}

// DisplayName 决定用谁的写法：用户写的和正式名只差空格、标点或简繁时，用用户的写法。
func DisplayName(s bangumi.Subject, typed string) string {
	typed = strings.TrimSpace(typed)
	if typed != "" && zh.Key(typed) == zh.Key(s.Title()) {
		return typed
	}
	// 刚公布的番在 Bangumi 上常常还没有中文名，用户写了中文就用用户的。
	if s.NameCN == "" && zh.Han(typed) {
		return typed
	}
	return s.Title()
}

package engine

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/zh"
)

// Want 是用户想找的一部番。
type Want struct {
	Title  string `json:"title"`  // 中文名
	Origin string `json:"origin"` // 日文或英文原名
	Date   string `json:"date"`   // 2026-10
	Season string `json:"season"` // 1、2、剧场版……
}

// Template 是给其他 AI 看的说明：让它看图后按固定格式列出番剧，再粘贴回来。
const Template = `请看我发给你的图片（没有图片就看文字），把里面出现的每一部动画都列出来，按下面的格式回复。我会把你的回复直接粘贴到 AY-Anime 里自动识别。

要求：
1. 只回复一个代码块，前后不要写其他话。
2. 第一行固定写 AY-ANIME v1，最后一行固定写 END。
3. 中间每行一部，四项用竖线隔开：中文名 | 日文或英文原名 | 开播年月 | 第几季
4. 中文名写通行的正式译名。开播年月写成 2026-10 这样。第几季写数字，剧场版写“剧场版”。不确定的项留空，但竖线要保留。
5. 图里的每一部都要列，不要漏，也不要写图里没有的。

格式示例（只是示例，不要照抄里面的番）：
` + "```" + `
AY-ANIME v1
示例番名 | サンプル | 2026-10 | 1
另一部示例 | Another Sample |  | 2
END
` + "```"

var (
	reHead    = regexp.MustCompile(`(?i)^\W*AY[-_ ]?ANIME\s*v?\d*\W*$`)
	reEnd     = regexp.MustCompile(`(?i)^\W*END\W*$`)
	reBullet  = regexp.MustCompile(`^\s*(?:[-*•·●○▪◆■□☐☑✅✔️]+|[(（\[【]?\d{1,3}[)）\]】.、．:：]|\d{1,3}\s+(?:[-–—]\s+)?)\s*`)
	reYM      = regexp.MustCompile(`((?:19|20)\d\d)\s*[-/.年]\s*(\d{1,2})`)
	reCells   = regexp.MustCompile(`\s*[|｜\t]\s*`)
	reDivider = regexp.MustCompile(`^[\s|｜:：\-—–=+]+$`)
	reQuotes  = regexp.MustCompile(`《([^》]+)》`)
	reTalk    = regexp.MustCompile(`^(帮我|请帮|请把|请在|麻烦|我要|我想|我准备|把|以下|如下|下面|这些|这是|图片|图中|识别|好的|共\s*\d)|(有哪些|怎么样|怎么办|推荐一下|好看的番|几集了)`)
)

func isTemplate(text string) bool { return strings.Contains(text, "示例番名 | サンプル") }

// ParseList 从文字里读出番剧清单。能读懂范本格式，也能读懂表格、JSON、编号列表和每行一个名字。
// 不是清单（比如一句普通的话）时返回空。sure 为 false 表示只是几行短句，可能不是清单。
func ParseList(text string) (list []Want, sure bool) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r", ""))
	if isTemplate(text) {
		// 把整段说明连同 AI 的回答一起粘进来时，只看说明后面的部分。
		i := strings.LastIndex(text, "另一部示例 | Another Sample |  | 2\nEND")
		text = strings.TrimSpace(strings.TrimPrefix(text[i:], "另一部示例 | Another Sample |  | 2\nEND"))
		text = strings.TrimSpace(strings.TrimPrefix(text, "```"))
	}
	if l := parseJSON(text); len(l) > 0 {
		return tidy(l), true
	}
	lines := strings.Split(text, "\n")
	head := -1
	for i, l := range lines {
		if reHead.MatchString(l) {
			head = i
		}
	}
	var out []Want
	loose := map[string]bool{} // 没有任何格式的行
	bars, marks, plain, talk := 0, 0, 0, 0
	for i, l := range lines {
		if i <= head {
			continue
		}
		if head >= 0 && reEnd.MatchString(l) {
			break
		}
		l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "`"))
		if l == "" || reDivider.MatchString(l) {
			continue
		}
		bulleted := reBullet.MatchString(l)
		cut := strings.TrimSpace(reBullet.ReplaceAllString(l, ""))
		if cut != "" {
			l = cut
		}
		barred := strings.ContainsAny(l, "|｜")
		l = strings.Trim(l, "|｜ ")
		if cells := reCells.Split(l, -1); len(cells) > 1 {
			// 表格里第一列可能是序号。
			if len(cells) > 2 && regexp.MustCompile(`^\d{1,3}\.?$`).MatchString(cells[0]) {
				cells = cells[1:]
			}
			w := fromCells(cells)
			if w.Title == "" && w.Origin == "" || w.Title == "序号" || strings.Contains(w.Title, "中文名") || strings.Contains(w.Title, "番名") || w.Title == "名称" || w.Title == "标题" {
				continue
			}
			bars++
			out = append(out, w)
			continue
		}
		if ms := reQuotes.FindAllStringSubmatch(l, -1); len(ms) > 0 && (len(ms) > 1 || bulleted || strings.HasPrefix(l, "《")) {
			for _, m := range ms {
				w := fromName(m[1])
				w.Date = ym(l)
				out = append(out, w)
			}
			marks += len(ms)
			continue
		}
		if head < 0 && reTalk.MatchString(l) && !bulleted || strings.HasSuffix(l, "：") || strings.HasSuffix(l, ":") {
			talk++
			continue
		}
		if len([]rune(l)) <= 60 {
			if bulleted {
				marks++
			} else {
				plain++
				loose[fromName(l).Title] = !barred
			}
			out = append(out, fromName(l))
		} else {
			talk++
		}
	}
	if bars >= 2 { // 表格前后的“清单”“以上”之类的短句不是番名
		out = slices.DeleteFunc(out, func(w Want) bool { return loose[w.Title] && w.Origin == "" && w.Date == "" })
	}
	out = tidy(out)
	switch {
	case head >= 0 || bars > 0 || marks >= 2:
		return out, len(out) > 0
	case plain >= 2 && talk == 0:
		return out, false
	}
	return nil, false
}

func fromCells(c []string) Want {
	var w Want
	names := []string{}
	for i, x := range c {
		x = strings.Trim(strings.TrimSpace(x), "《》*`")
		switch {
		case ym(x) != "" && len([]rune(x)) <= 12:
			w.Date = ym(x)
		case i >= 2 && (seasonOf(x) != "" || regexp.MustCompile(`^\d{1,2}$`).MatchString(x)):
			if w.Season = seasonOf(x); w.Season == "" {
				w.Season = x
			}
		case i >= 2 && (strings.Contains(x, "剧场") || strings.EqualFold(x, "movie") || strings.Contains(x, "电影")):
			w.Season = "剧场版"
		case i < 2:
			names = append(names, x)
		}
	}
	if len(names) > 0 {
		w.Title = names[0]
	}
	if len(names) > 1 {
		w.Origin = names[1]
	}
	if w.Title == "" {
		w.Title, w.Origin = w.Origin, ""
	}
	return w
}

// fromName 处理“番名（日文名）2026年10月”这类写法。
func fromName(s string) Want {
	w := Want{Date: ym(s)}
	if w.Date != "" {
		s = reYM.ReplaceAllString(s, "")
		s = strings.NewReplacer("月开播", "", "月新番", "", "月", "", "()", "", "（）", "").Replace(s)
	}
	s = strings.Trim(strings.TrimSpace(s), "《》「」*`,，;；、-— ")
	for _, sep := range []string{" / ", "／", " - ", " — ", "："} {
		if a, b, ok := strings.Cut(s, sep); ok && sep != "：" && a != "" && b != "" {
			s, w.Origin = strings.TrimSpace(a), strings.TrimSpace(b)
			break
		}
	}
	if i := strings.IndexAny(s, "（("); i > 0 && w.Origin == "" {
		in := strings.Trim(s[i:], "（()） ")
		if seasonOf(in) == "" && len([]rune(in)) > 2 {
			s, w.Origin = strings.TrimSpace(s[:i]), in
		}
	}
	w.Title = strings.Trim(s, "《》 ")
	return w
}

func ym(s string) string {
	m := reYM.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	if len(m[2]) == 1 {
		m[2] = "0" + m[2]
	}
	if m[2] > "12" || m[2] == "00" {
		return ""
	}
	return m[1] + "-" + m[2]
}

func seasonOf(s string) string {
	if n := release.SeasonOf(s); n > 0 {
		return strconv.Itoa(n)
	}
	return ""
}

func parseJSON(text string) []Want {
	i, j := strings.IndexAny(text, "[{"), strings.LastIndexAny(text, "]}")
	if i < 0 || j <= i {
		return nil
	}
	var v any
	if json.Unmarshal([]byte(text[i:j+1]), &v) != nil {
		return nil
	}
	if m, ok := v.(map[string]any); ok {
		for _, x := range m {
			if l, ok := x.([]any); ok {
				v = l
			}
		}
	}
	l, _ := v.([]any)
	var out []Want
	for _, x := range l {
		switch x := x.(type) {
		case string:
			out = append(out, fromName(x))
		case map[string]any:
			get := func(keys ...string) string {
				for _, k := range keys {
					switch v := x[k].(type) {
					case string:
						if v != "" {
							return v
						}
					case float64:
						return strconv.FormatFloat(v, 'f', -1, 64)
					}
				}
				return ""
			}
			w := Want{Title: get("中文名", "title", "name_cn", "nameCn", "chinese", "番名", "名称", "name"), Origin: get("原名", "日文名", "origin", "original", "japanese", "name_jp"), Date: ym(get("开播年月", "date", "开播")), Season: get("第几季", "season", "季")}
			if w.Title == "" {
				w.Title, w.Origin = w.Origin, ""
			}
			out = append(out, w)
		}
	}
	return out
}

// tidy 去掉空的和重复的，最多 80 部。
func tidy(l []Want) []Want {
	seen := map[string]bool{}
	var out []Want
	for _, w := range l {
		w.Title, w.Origin = strings.TrimSpace(w.Title), strings.TrimSpace(w.Origin)
		k := zh.Key(w.Title)
		if k == "" || seen[k+w.Season] || len(out) >= 80 {
			continue
		}
		seen[k+w.Season] = true
		out = append(out, w)
	}
	return out
}

package zh

import (
	"embed"
	"strings"
	"unicode/utf8"
)

// 词典取自 OpenCC（Apache-2.0，见 dict/LICENSE）。
//
//go:embed dict/*.txt
var files embed.FS

// dict 是一本词典。long 记着以某个字开头的词最长有几个字，查词时不用多试。
type dict struct {
	words map[string]string
	long  map[rune]int
}

// converter 依次做几轮替换；每轮有几本词典，排在前面的先查。
type converter [][]*dict

func open(name string) *dict {
	b, _ := files.ReadFile("dict/" + name + ".txt")
	s := string(b)
	d := &dict{make(map[string]string, strings.Count(s, "\n")+1), map[rune]int{}}
	for line := range strings.Lines(s) {
		from, to, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		to, _, _ = strings.Cut(to, " ") // 有几种写法时用第一种
		d.words[from] = to
		r, _ := utf8.DecodeRuneInString(from)
		d.long[r] = max(d.long[r], utf8.RuneCountInString(from))
	}
	return d
}

// find 找出 s 开头最长的词，返回它占几个字节和替换成什么。
func (d *dict) find(s string, first rune) (int, string) {
	var ends [32]int
	n, most := 0, min(d.long[first], len(ends))
	for i, r := range s {
		if n == most {
			break
		}
		ends[n] = i + utf8.RuneLen(r)
		n++
	}
	for ; n > 0; n-- {
		if to, ok := d.words[s[:ends[n-1]]]; ok {
			return ends[n-1], to
		}
	}
	return 0, ""
}

func (c converter) convert(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	for _, round := range c {
		var b strings.Builder
		b.Grow(len(s))
		for s != "" {
			r, n := utf8.DecodeRuneInString(s)
			to := s[:n]
			for _, d := range round {
				if k, t := d.find(s, r); k > 0 {
					n, to = k, t
					break
				}
			}
			b.WriteString(to)
			s = s[n:]
		}
		s = b.String()
	}
	return s
}

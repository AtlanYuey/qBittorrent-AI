// Package zh 提供简繁转换和用于比较番名的归一化。
package zh

import (
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	once            sync.Once
	t2s, s2t, tw2sp converter
)

func load() {
	once.Do(func() {
		ts := []*dict{open("TSPhrases"), open("TSCharacters")}
		t2s = converter{ts}
		s2t = converter{{open("STPhrases"), open("STCharacters")}}
		tw2sp = converter{{open("TWPhrasesRev"), open("TWVariantsRevPhrases"), open("TWVariantsRev")}, ts}
	})
}

// ToSimplified 逐字转简体。
func ToSimplified(s string) string { load(); return t2s.convert(s) }

// ToTraditional 逐字转繁体。
func ToTraditional(s string) string { load(); return s2t.convert(s) }

// SubtitleToSimplified 把台湾正体字幕转成大陆用词的简体。
func SubtitleToSimplified(s string) string { load(); return tw2sp.convert(s) }

// Key 把番名归一化：转简体、全角转半角、小写，只保留文字和数字。
func Key(s string) string {
	s = strings.ToLower(ToSimplified(norm.NFKC.String(s)))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Han 判断是不是中文写的名字：有汉字、没有假名。
func Han(s string) bool {
	han := false
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return false
		}
		han = han || unicode.Is(unicode.Han, r)
	}
	return han
}

// Script 判断一段中文是简体还是繁体。返回 "chs"、"cht" 或 ""（不是中文 / 无法判断）。
func Script(s string) string {
	load()
	var han, kana, simp, trad int
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Han, r):
			han++
		}
	}
	// 日语字幕假名占比很高；中文字幕偶尔夹带几个假名。
	if han < 10 || kana*4 > han {
		return ""
	}
	a, b := []rune(s), []rune(t2s.convert(s))
	c := []rune(s2t.convert(s))
	if len(a) == len(b) {
		for i := range a {
			if a[i] != b[i] {
				trad++
			}
		}
	}
	if len(a) == len(c) {
		for i := range a {
			if a[i] != c[i] {
				simp++
			}
		}
	}
	if simp == 0 && trad == 0 {
		return ""
	}
	if simp >= trad {
		return "chs"
	}
	return "cht"
}

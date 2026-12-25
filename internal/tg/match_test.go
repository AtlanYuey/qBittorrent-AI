package tg

import "testing"

func TestParseName(t *testing.T) {
	// 文件名取自 @anime_chinese_subtitles 2026-12 的真实消息。
	cases := []struct {
		f, lang, title, plat string
		season               int
		ep                   float64
	}{
		{"CHS_FX戰士久留美 12_Crunchyroll.ass", "chs", "FX戰士久留美", "Crunchyroll", 0, 12},
		{"CHS FX戰士久留美 EP12_Crunchyroll.ass", "chs", "FX戰士久留美", "Crunchyroll", 0, 12},
		{"CHT FX戰士久留美 第11話_YouTube.srt", "cht", "FX戰士久留美", "YouTube", 0, 11},
		{"CHS_冰劍的魔術師將要統一世界S02_第12集_CatchPlay.srt", "chs", "冰劍的魔術師將要統一世界S02", "CatchPlay", 2, 12},
		{"CHS 惡魔紋章 9_Amazon.srt", "chs", "惡魔紋章", "Amazon", 0, 9},
		{"CHS 東京復仇者三天戰爭篇第四季 13_Disney.srt", "chs", "東京復仇者三天戰爭篇第四季", "Disney", 4, 13},
		{"CHS 暗部共生少女 EP11_meWATCH.srt", "chs", "暗部共生少女", "meWATCH", 0, 11},
	}
	for _, c := range cases {
		n := ParseName(c.f)
		if n.Lang != c.lang || n.Title != c.title || n.Platform != c.plat || n.Episode != c.ep || n.Season != c.season {
			t.Errorf("%s → %+v", c.f, n)
		}
	}
}

func TestWant(t *testing.T) {
	w := Want{Names: []string{"FX战士久留美", "FX Senshi Kurumi-chan"}, Season: 1, Episode: 12}
	if !w.Match(ParseName("CHS_FX戰士久留美 12_Crunchyroll.ass")) || w.Match(ParseName("CHS_FX戰士久留美 11_Crunchyroll.ass")) || w.Match(ParseName("CHS_FX戰士久留美S02 12_Crunchyroll.ass")) {
		t.Error("第一季匹配错误")
	}
	s2 := Want{Names: []string{"冰剑的魔术师将要统一世界 第二季"}, Season: 2, Episode: 12, Sort: 24}
	if !s2.Match(ParseName("CHS_冰劍的魔術師將要統一世界S02_第12集_CatchPlay.srt")) || !s2.Match(ParseName("CHS 冰劍的魔術師將要統一世界 24_Viu.srt")) || s2.Match(ParseName("CHS 冰劍的魔術師將要統一世界 12_Viu.srt")) {
		t.Error("第二季匹配错误")
	}
	if Rank(ParseName("CHS_FX戰士久留美 12_Crunchyroll.ass"), "CR") <= Rank(ParseName("CHS FX戰士久留美 EP12_meWATCH.srt"), "CR") {
		t.Error("CR 视频应优先 CR 字幕")
	}
}

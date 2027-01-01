package zh

import "testing"

func TestConvert(t *testing.T) {
	for _, c := range []struct {
		f          func(string) string
		name, a, b string
	}{
		{ToSimplified, "转简体", "葬送的芙莉蓮 第二季", "葬送的芙莉莲 第二季"},
		{ToSimplified, "多义字", "乾坤、乾燥", "乾坤、干燥"},
		{ToTraditional, "转繁体", "头发发财，以后皇后", "頭髮發財，以後皇后"},
		{ToTraditional, "长词", "塔什库尔干塔吉克自治县", "塔什庫爾干塔吉克自治縣"},
		{SubtitleToSimplified, "台湾用词", "這個軟體的滑鼠", "这个软件的鼠标"},
		{SubtitleToSimplified, "夹着别的字", "{\\i1}フェルン😀\\N說話", "{\\i1}フェルン😀\\N说话"},
		{ToSimplified, "坏掉的编码", "a\xff蓮", "a\uFFFD莲"},
		{ToSimplified, "空的", "", ""},
	} {
		if g := c.f(c.a); g != c.b {
			t.Errorf("%s：%q 变成 %q，应该是 %q", c.name, c.a, g, c.b)
		}
	}
	if g := Script("這個時候應該說些什麼才好呢，我們過去吧"); g != "cht" {
		t.Error("繁体认成了", g)
	}
	if g := Script("这个时候应该说些什么才好呢，我们过去吧"); g != "chs" {
		t.Error("简体认成了", g)
	}
}

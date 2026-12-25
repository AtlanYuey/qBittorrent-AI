package engine

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
)

func TestNames(t *testing.T) {
	s := bangumi.Subject{ID: 622288, NameCN: "FX战士久留美", Name: "FX戦士くるみちゃん", Date: "2026-10-01"}
	name := DisplayName(s, "FX 战士久留美")
	if name != "FX 战士久留美" || DisplayName(s, "久留美") != "FX战士久留美" {
		t.Error("显示名不对：", name)
	}
	if d := ShowDir("{year}-{month}/{title}", s, name, time.Now()); d != filepath.Join("2026-10", "FX 战士久留美") {
		t.Error("目录不对：", d)
	}
	for d, want := range map[string]string{"2026-12-28": "2027-01", "2026-09-30": "2026-10", "2026-07-03": "2026-07", "2026-03-29": "2026-04", "2026-02-10": "2026-01"} {
		s.Date = d
		if got := ShowDir("{year}-{month}/{title}", s, "x", time.Now()); filepath.Dir(got) != want {
			t.Errorf("%s → %s，应为 %s", d, got, want)
		}
	}
	if got := FileBase("{title} S{season}E{ep}", "Re:从零/开始?", 2, 7.5); got != "Re：从零／开始？ S02E07.5" {
		t.Error(got)
	}
	if SafeName("..") == ".." || SafeName("con") != "_con" || SafeName("a. ") != "a" {
		t.Error("危险名字没有处理")
	}
}

func TestParseRule(t *testing.T) {
	cases := []struct{ in, action, title, source string }{
		{"我要追《FX 战士久留美》", "add", "FX 战士久留美", ""},
		{"我想看 FX战士久留美", "add", "FX战士久留美", ""},
		{"帮我追 FX战士久留美 吧", "add", "FX战士久留美", ""},
		{"FX战士久留美", "add", "FX战士久留美", ""},
		{"暂停《FX战士久留美》", "pause", "FX战士久留美", ""},
		{"把《FX战士久留美》换成桜都字幕组", "switch", "FX战士久留美", "桜都字幕组"},
		{"《FX战士久留美》更新到第几集了", "status", "FX战士久留美", ""},
		{"检查更新", "check", "", ""},
	}
	for _, c := range cases {
		g := parseRule(c.in)
		if g.Action != c.action || g.Title != c.title || g.Source != c.source {
			t.Errorf("%s → %+v", c.in, g)
		}
	}
}

func parseInfo(t string) release.Info { return release.Parse(t) }

func TestEpRanges(t *testing.T) {
	for want, eps := range map[string][]float64{"01-06、15、17-18": {1, 2, 3, 4, 5, 6, 15, 17, 18}, "04": {4}, "11-12、12.5": {12.5, 11, 12}} {
		if got := EpRanges(eps); got != want {
			t.Errorf("%v → %s，应为 %s", eps, got, want)
		}
	}
}

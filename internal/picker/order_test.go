package picker

import (
	"fmt"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

type rel struct {
	title string
	after time.Duration
	mb    int64
}

var airing = bangumi.Subject{ID: 1, NameCN: "葬送的芙莉莲", Name: "葬送のフリーレン", Date: "2026-12-01", Episodes: func() (l []bangumi.Episode) {
	for i := range 12 {
		l = append(l, bangumi.Episode{Ep: float64(i + 1), Sort: float64(i + 1), AirDate: at("2026-12-01 00:00").AddDate(0, 0, 7*i).Format("2006-01-02")})
	}
	return
}()}

var newPrefs = Prefs{Order: []string{"CR", "B-Global", TierFansub, "Baha"}, Rippers: []string{"黒ネズミたち", "ANi"}, Groups: []string{"喵萌奶茶屋", "LoliHouse"}, HasTelegram: true}

// first 模拟第 1 集开播后每 5 分钟检查一次，返回最先下载的是哪个、开播后多久。
func first(t *testing.T, p Prefs, rels ...rel) (string, time.Duration) {
	t.Helper()
	t0 := at("2026-12-01 20:00")
	var items []source.Item
	for _, r := range rels {
		items = append(items, source.Item{Hash: r.title, Title: r.title, SubjectID: 1, Published: t0.Add(r.after), Size: r.mb << 20, Info: release.Parse(r.title)})
	}
	m, wait := NewMatcher(airing), 6*time.Hour
	for d := time.Duration(0); d <= 12*time.Hour; d += 5 * time.Minute {
		now := t0.Add(d)
		r := Analyze(upTo(items, now), m, p, now)
		b := r.Best()
		if !r.Lockable(b, wait, now) {
			b = nil
		}
		if c := r.Choose(1, b, wait, now); c != nil && c.Item.Hash != "" {
			return c.Item.Title, d
		}
	}
	return "", 0
}

func TestOrder(t *testing.T) {
	name := func(group, tail string) string {
		return fmt.Sprintf("[%s] 葬送的芙莉莲 / Sousou no Frieren - 01 %s", group, tail)
	}
	kuro := func(src string) string { return name("黒ネズミたち", "("+src+" 1920x1080 AVC AAC MKV)") }
	ani := name("ANi", "[1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]")
	nix := name("Nix-Raws", "[CR WEB-DL 1080p AVC AAC][简繁内封]")
	fan := name("某字幕组", "[WebRip][1080p][简日内嵌]")
	h, m := time.Hour, time.Minute
	for _, c := range []struct {
		what  string
		rels  []rel
		want  string
		after time.Duration
	}{
		{"B-Global、CR、Baha 先后出现：等 CR", []rel{{kuro("B-Global"), 0, 400}, {kuro("CR"), 90 * m, 900}, {kuro("Baha"), 3 * h, 350}}, kuro("CR"), 90 * m},
		{"简体字幕组和 Baha 同时出现：要字幕组", []rel{{kuro("Baha"), 0, 350}, {fan, 0, 350}}, fan, 6 * h},
		{"两个组的 Baha，ANi 早 2 小时：仍要黒ネズミたち", []rel{{ani, 0, 350}, {kuro("Baha"), 2 * h, 350}}, kuro("Baha"), 6 * h},
		{"黒ネズミたち没有时用 ANi", []rel{{ani, 0, 350}}, ani, 6 * h},
		{"Nix-Raws 的 CR 先出，黒ネズミたち晚 20 分钟：等得到", []rel{{nix, 0, 1300}, {kuro("CR"), 20 * m, 900}}, kuro("CR"), 20 * m},
		{"黒ネズミたち一直没有 CR：1 小时后用别的组的 CR", []rel{{nix, 0, 1300}}, nix, h},
		{"字幕组里选画面更精细的，不选最小的", []rel{
			{name("小文件组", "[WebRip][1080p][HEVC][简繁内封]"), 0, 180},
			{name("精细组", "[WebRip 1080p HEVC-10bit AAC][简繁内封字幕]"), 30 * m, 700},
			{name("普通组", "[WebRip][1080p][AVC][简繁内封]"), 0, 500}}, name("精细组", "[WebRip 1080p HEVC-10bit AAC][简繁内封字幕]"), 6 * h},
		{"条件完全一样、差 20 分钟：先发布的优先", []rel{{name("b组", "[1080p][AVC][简日内嵌]"), 0, 350}, {name("a组", "[1080p][AVC][简日内嵌]"), 20 * m, 350}}, name("b组", "[1080p][AVC][简日内嵌]"), 6 * h},
	} {
		got, d := first(t, newPrefs, c.rels...)
		if got != c.want || d != c.after {
			t.Errorf("%s\n 得到 %s（%v）\n 应为 %s（%v）", c.what, got, d, c.want, c.after)
		}
	}
}

func TestGroupNames(t *testing.T) {
	l := []string{"ANi", "黒ネズミたち", "喵萌奶茶屋"}
	for name, want := range map[string]int{"ANi": 0, "ani": 0, "AniBT": -1, "Mani": -1, "黒ネズミたち": 1, "喵萌奶茶屋&LoliHouse": 2, "LoliHouse": -1, "": -1} {
		if got := indexKey(l, name); got != want {
			t.Errorf("%q：%d，应为 %d", name, got, want)
		}
	}
}

package picker

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

// testdata/fx.json 是 2026-12-26 从各站抓取的《FX 战士久留美》真实发布列表。
func load(t *testing.T) ([]source.Item, *Matcher) {
	b, err := os.ReadFile("testdata/fx.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw []struct {
		Title, Magnet string
		CreatedAt     time.Time
		SubjectID     int
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	var items []source.Item
	for _, r := range raw {
		items = append(items, source.Item{Hash: source.HashOf(r.Magnet), Title: r.Title, Published: r.CreatedAt, SubjectID: r.SubjectID, Info: release.Parse(r.Title)})
	}
	s := bangumi.Subject{ID: 622288, Name: "FX戦士くるみちゃん", NameCN: "FX战士久留美", Date: "2026-10-01", Total: 12, Aliases: []string{"FX Senshi Kurumi-chan"}}
	for i := 1; i <= 12; i++ {
		s.Episodes = append(s.Episodes, bangumi.Episode{Ep: float64(i), Sort: float64(i)})
	}
	return items, NewMatcher(s, "FX 战士久留美")
}

var prefs = Prefs{Order: []string{"CR", "B-Global", "Baha", TierFansub}, Groups: []string{"桜都字幕组", "LoliHouse"}, HasTelegram: true}

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.FixedZone("CST", 8*3600))
	if err != nil {
		panic(err)
	}
	return t
}

func upTo(items []source.Item, now time.Time) (out []source.Item) {
	for _, it := range items {
		if !it.Published.After(now) {
			out = append(out, it)
		}
	}
	return
}

func TestFinishedShow(t *testing.T) {
	items, m := load(t)
	now := at("2026-12-26 12:00")
	r := Analyze(items, m, prefs, now)
	for i, tr := range r.Tracks {
		if i < 14 {
			t.Logf("%-28s tier=%d score=%.0f ok=%v eps=%v lag=%.1fh %v", tr.Group+" "+tr.Source+" "+tr.Sub, tr.Tier, tr.Score, tr.Eligible, len(tr.Numbers), tr.LagHours, tr.Reasons)
		}
	}
	best := r.Best()
	if best == nil || best.Group != "Nix-Raws" || best.Source != "CR" {
		t.Fatalf("主源应为 Nix-Raws CR，得到 %+v", best)
	}
	for ep := 1.0; ep <= 12; ep++ {
		c := r.Choose(ep, best, 6*time.Hour, now)
		if c == nil || c.Fallback || c.Item.Hash == "" {
			t.Errorf("第 %g 集没有从主源取得：%+v", ep, c)
		}
	}
	// 用户改成只要字幕组。
	p := prefs
	p.Order = []string{TierFansub}
	if b := Analyze(items, m, p, now).Best(); b.TierName != TierFansub || b.Sub == "" {
		t.Errorf("应选字幕组线路：%+v", b)
	} else {
		t.Logf("只要字幕组时：%s %s %.0f", b.Group, b.Sub, b.Score)
	}
}

// 重演第 10 集：Nix-Raws 晚了 13 天。应先等 6 小时，再用备用源。
func TestFallbackReplay(t *testing.T) {
	items, m := load(t)
	run := func(ts string) (*Track, *Choice) {
		now := at(ts)
		r := Analyze(upTo(items, now), m, prefs, now)
		return r.Best(), r.Choose(10, r.Best(), 6*time.Hour, now)
	}
	p, c := run("2026-12-03 20:32")
	if p == nil || p.Group != "Nix-Raws" || c == nil || c.WaitTill.IsZero() {
		t.Fatalf("刚播出时应等待主源：%+v %+v", p, c)
	}
	p, c = run("2026-12-04 08:00")
	if p.Group != "Nix-Raws" || c == nil || !c.Fallback || c.Item.Hash == "" {
		t.Fatalf("超时后应启用备用源：%+v %+v", p, c)
	}
	t.Logf("备用源：%s", c.Item.Title)
	if _, c = run("2026-12-16 14:00"); c.Fallback || c.Track.Group != "Nix-Raws" {
		t.Fatalf("主源补发后应换回主源：%+v", c)
	}
}

func TestSecondSeasonNumbering(t *testing.T) {
	s := bangumi.Subject{ID: 1, NameCN: "重生者的魔法一定要特别 第二季", Date: "2026-10-01"}
	for i := 1; i <= 12; i++ {
		s.Episodes = append(s.Episodes, bangumi.Episode{Ep: float64(i), Sort: float64(i + 12)})
	}
	m := NewMatcher(s, "Kikansha no Mahou wa Tokubetsu desu")
	mk := func(title string) source.Item {
		return source.Item{Hash: title, Title: title, Published: at("2026-12-24 01:26"), Info: release.Parse(title)}
	}
	items := []source.Item{
		mk("[黒ネズミたち] 重生者的魔法一定要特別 第二季 / Kikansha no Mahou wa Tokubetsu desu 2nd Season - 24 (B-Global 1920x1080 HEVC AAC MKV)"),
		mk("[Nix-Raws] 重生者的魔法一定要特别 第二季 / Kikansha no Mahou wa Tokubetsu desu S02E12 [CR WEB-DL 1080p AVC AAC][简繁内封]"),
		mk("[Nix-Raws] 重生者的魔法一定要特别 / Kikansha no Mahou wa Tokubetsu desu S01E12 [CR WEB-DL 1080p AVC AAC][简繁内封]"),
	}
	r := Analyze(items, m, prefs, at("2026-12-24 02:00"))
	if len(r.Tracks) != 2 {
		t.Fatalf("应只有两条第二季线路：%d", len(r.Tracks))
	}
	for _, tr := range r.Tracks {
		if _, ok := tr.Eps[12]; !ok || len(tr.Eps) != 1 {
			t.Errorf("%s 的集数换算错误：%v", tr.Group, tr.Numbers)
		}
	}
}

func TestLearnRomaji(t *testing.T) {
	items, m := load(t)
	s := m.Subject
	s.Aliases = nil
	m = NewMatcher(s)
	got := m.Learn(items)
	if len(got) == 0 || got[0] != "FX Senshi Kurumi-chan" {
		t.Fatalf("没有学到罗马音：%q", got)
	}
	t.Logf("%q", got)
}

// 老番：没有完整的单集线路时用整季合集，连续编号的第二季不能混进来。
func TestOldShowPrefersBatch(t *testing.T) {
	s := bangumi.Subject{ID: 400602, NameCN: "葬送的芙莉莲", Name: "葬送のフリーレン", Date: "2023-09-29"}
	d := at("2023-09-29 00:00")
	for i := 0; i < 28; i++ {
		s.Episodes = append(s.Episodes, bangumi.Episode{Ep: float64(i + 1), Sort: float64(i + 1), AirDate: d.AddDate(0, 0, 7*i).Format("2006-01-02")})
	}
	var items []source.Item
	for _, title := range []string{
		"[千夏字幕组][葬送的芙莉莲_Sousou no Frieren][第29-38话][1080p_HEVC][简繁内封][合集]",
		"[Beatrice-Raws] 葬送的芙莉莲/Sousou no Frieren / Frieren: Beyond Journey`s End (Vol 01-02) [BDRip 1920x1080 HEVC TrueHD]",
		"[❀拨雪寻春❀] 葬送的芙莉莲 / 葬送のフリーレン / Sousou no Frieren [01-28 Fin][BDRip][HEVC-10bit 1080p][简繁日内封]",
		"[❀拨雪寻春❀] 葬送的芙莉莲 / 葬送のフリーレン / Sousou no Frieren - 07 [BDRip][HEVC-10bit 1080p][简繁日内封]",
		"[千夏字幕组][葬送的芙莉莲_Sousou no Frieren][第30话][1080p_HEVC][简繁内封]",
	} {
		items = append(items, source.Item{Hash: title, Title: title, SubjectID: 400602, Published: at("2026-05-11 00:00"), Info: release.Parse(title)})
	}
	now := at("2026-12-26 00:00")
	r := Analyze(items, NewMatcher(s), prefs, now)
	if _, ok := r.First[30]; ok {
		t.Error("第二季的第 30 集不该算进来")
	}
	for _, ep := range []float64{1, 7, 28} {
		if c := r.Choose(ep, nil, 6*time.Hour, now); c == nil || !c.Batch || c.Item.Info.To != 28 {
			t.Errorf("第 %g 集应来自 01-28 合集：%+v", ep, c)
		}
	}
}

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

// 从 2.0 升级：关掉的站保持关掉，新增的站默认打开，用户改过的来源顺序不动。
func TestUpgrade(t *testing.T) {
	dir := t.TempDir()
	root, _ := json.Marshal(filepath.Join(dir, "追番")) // 各系统的完整路径写法不同
	old := `{"root":` + string(root) + `,"order":["CR","B-Global","字幕组","Baha"],"groups":["喵萌奶茶屋"],"sites":["AnimeGarden","蜜柑计划","AniBT"],"pollMinutes":15,"waitHours":6,"llm":{"provider":"google","kind":"openai","baseUrl":"https://example.com","key":"K","model":"m","vision":true}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Get()
	if len(c.SitesOff) != 1 || c.SitesOff[0] != "Nyaa" || len(c.Sites()) != len(source.Builtin)-1 {
		t.Errorf("资源站：关掉 %v，打开 %d 个", c.SitesOff, len(c.Sites()))
	}
	if c.Order[3] != "Baha" || c.DayEnd != 30 || c.DayZone != "cst" || !slices.Equal(c.Rippers, []string{"黒ネズミたち", "ANi"}) || c.Groups[0] != "喵萌奶茶屋" {
		t.Errorf("%+v", c)
	}
	if len(c.AIs) != 1 || c.AIs[0] != (AI{"1", "google", "openai", "https://example.com", "K", "m", true}) || c.AIWait != 45 {
		t.Errorf("AI 没有带过来：%+v", c.AIs)
	}
	if err := s.Update(func(c *Config) { c.Feeds = append(c.Feeds, Feed{"我的站", "https://example.com/rss?q={q}"}) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(c *Config) { c.Feeds = append(c.Feeds, Feed{"Nyaa", "https://example.com/rss"}) }); err == nil {
		t.Error("名称重复应拒绝")
	}
	s, _ = Open(dir)
	c = s.Get()
	if len(c.AIs) != 1 || c.AIs[0].Key != "K" {
		t.Error(c.AIs)
	}
	if len(c.Feeds) != 1 || len(c.SitesOff) != 1 || len(c.Sites()) != len(source.Builtin) {
		t.Errorf("重新打开后不对：%+v %v", c.Feeds, c.SitesOff)
	}
	if x := c.AllSites()[len(source.Builtin)]; x.Search == "" || x.Latest != "https://example.com/rss?q=" || !x.Custom {
		t.Errorf("%+v", x)
	}
}

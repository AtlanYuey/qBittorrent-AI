// Package config 保存程序设置。密码、密钥在 Windows 上用 DPAPI 加密后写盘。
package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/ass"
	"github.com/AtlanYuey/qBittorrent-AI/internal/picker"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

// Secret 写盘时自动加密。
type Secret string

func (s Secret) MarshalJSON() ([]byte, error) {
	if s == "" {
		return []byte(`""`), nil
	}
	b, err := Protect([]byte(s))
	if err != nil {
		return nil, err
	}
	return json.Marshal("enc:" + base64.StdEncoding.EncodeToString(b))
}

func (s *Secret) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if e, ok := strings.CutPrefix(v, "enc:"); ok {
		raw, err := base64.StdEncoding.DecodeString(e)
		if err != nil {
			return err
		}
		p, err := Unprotect(raw)
		if err != nil {
			*s = "" // 换了电脑或 Windows 账号就解不开，让用户重新填写
			return nil
		}
		v = string(p)
	}
	*s = Secret(v)
	return nil
}

// Feed 是用户添加的资源站。
type Feed struct {
	Name string `json:"name"`
	URL  string `json:"url"` // RSS 地址，里面可以有 {q}
}

// AllSites 返回内置的和用户添加的全部资源站。
func (c Config) AllSites() []source.Site {
	l := slices.Clone(source.Builtin)
	for _, f := range c.Feeds {
		l = append(l, source.Custom(f.Name, f.URL))
	}
	return l
}

// Sites 返回打开着的资源站。
func (c Config) Sites() []source.Site {
	return slices.DeleteFunc(c.AllSites(), func(s source.Site) bool { return slices.Contains(c.SitesOff, s.Name) })
}

// Zone 返回“最近更新”用的时区。
func (c Config) Zone() *time.Location {
	switch c.DayZone {
	case "jst":
		return time.FixedZone("JST", 9*3600)
	case "local":
		return time.Local
	}
	return time.FixedZone("CST", 8*3600)
}

// Config 是全部设置。
type Config struct {
	Port         int    `json:"port"`
	LAN          bool   `json:"lan"`
	Web          bool   `json:"web"` // 允许用浏览器打开管理界面
	PasswordHash string `json:"passwordHash"`

	QB struct {
		URL  string `json:"url"`
		User string `json:"user"`
		Pass Secret `json:"pass"`
		Key  Secret `json:"key"`
	} `json:"qb"`

	Root         string `json:"root"`         // 保存根目录
	PathTemplate string `json:"pathTemplate"` // {year}-{month}/{title}
	FileTemplate string `json:"fileTemplate"` // {title} S{season}E{ep}

	Order       []string `json:"order"`
	Rippers     []string `json:"rippers"`    // 搬运组：CR、B-Global、Baha 片源的发布者，越靠前越优先
	RippersNew  []string `json:"rippersNew"` // 自动发现、用户还没排过的搬运组，彼此同级
	Groups      []string `json:"groups"`     // 偏好的字幕组
	Block       []string `json:"block"`
	SitesOff    []string `json:"sitesOff"`    // 关掉的资源站
	Feeds       []Feed   `json:"feeds"`       // 用户自己添加的资源站
	WaitHours   float64  `json:"waitHours"`   // 主源超过多久没更新就启用备用源
	Upgrade     bool     `json:"upgrade"`     // 主源补发后换回主源
	PollMinutes int      `json:"pollMinutes"` // 平时的检查间隔

	DayZone string `json:"dayZone"` // “最近更新”按哪里的时间：cst、jst、local
	DayEnd  int    `json:"dayEnd"`  // 一天算到几点，24～30，例如 26 表示凌晨 2 点前都算前一天

	SeedRatio float64 `json:"seedRatio"` // <0 不限制
	SeedDays  float64 `json:"seedDays"`  // <0 不限制

	Subtitle struct {
		Enabled  bool     `json:"enabled"`
		Look     ass.Look `json:"look"`
		Channels []string `json:"channels"`
		Suffix   string   `json:"suffix"` // 例如 .zh-CN，默认空（与视频完全同名）
	} `json:"subtitle"`

	TG struct {
		APIID   int    `json:"apiId"`
		APIHash Secret `json:"apiHash"`
	} `json:"tg"`

	AIs    []AI `json:"ais"`    // 接入的 AI，从上往下用
	AIWait int  `json:"aiWait"` // 多少秒没反应就换下一个，看图时翻倍

	Accounts []Account `json:"accounts,omitempty"` // 登录过的 ChatGPT 账号
	AIHost   string    `json:"aiHost,omitempty"`   // 登录 ChatGPT 时代表这台主端的随机编号

	Proxy struct {
		Mode string `json:"mode"` // system、none、custom
		URL  string `json:"url"`
	} `json:"proxy"`

	Notify struct {
		Telegram bool   `json:"telegram"`
		Webhook  string `json:"webhook"`
	} `json:"notify"`
}

// AI 是一个接入的模型。
type AI struct {
	ID       string `json:"id"`
	Provider string `json:"provider"` // 服务商编号，见 llm.Providers
	Kind     string `json:"kind"`     // claude、openai、chatgpt
	BaseURL  string `json:"baseUrl"`
	Key      Secret `json:"key"`
	Model    string `json:"model"`
	Vision   bool   `json:"vision"` // 这个模型能看图

	Account string `json:"account,omitempty"` // 用 ChatGPT 账号登录时是哪一个，对应 Account.Client
}

// Account 是一个登录过的 ChatGPT 账号。退出登录后只清掉令牌，下次登录还用同一个 Client。
type Account struct {
	Client  string    `json:"client"` // OpenAI 发给这个账号的编号（client_id）
	Sub     string    `json:"sub"`
	Email   string    `json:"email"`
	Plan    bool      `json:"plan"` // 用户同意了使用 ChatGPT 套餐
	Access  Secret    `json:"access"`
	Refresh Secret    `json:"refresh"`
	Expires time.Time `json:"expires"` // Access 到什么时候
	Renewed time.Time `json:"renewed"` // 上次换新令牌的时间
}

// Default 返回默认设置。
func Default() Config {
	var c Config
	c.Port, c.LAN = 8686, true
	c.QB.URL, c.QB.User = "http://127.0.0.1:8080", "admin"
	c.PathTemplate, c.FileTemplate = "{year}-{month}/{title}", "{title} S{season}E{ep}"
	c.Order = []string{"CR", "B-Global", picker.TierFansub, "Baha"} // Baha 是繁体而且烧在画面里，排在简体字幕组后面
	c.Rippers = []string{"黒ネズミたち", "ANi"}
	c.Groups = []string{"喵萌奶茶屋", "北宇治字幕组", "桜都字幕组", "LoliHouse", "绿茶字幕组"}
	c.DayZone, c.DayEnd = "cst", 30
	c.WaitHours, c.Upgrade, c.PollMinutes = 6, true, 15
	c.SeedRatio, c.SeedDays = 2, 7
	c.Subtitle.Enabled = true
	c.Subtitle.Look = ass.DefaultLook()
	c.Subtitle.Channels = []string{"anime_chinese_subtitles"}
	c.Proxy.Mode = "system"
	c.AIWait = 45
	return c
}

// Check 检查设置是否合理。
func (c *Config) Check() error {
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("端口要在 1 到 65535 之间")
	}
	if !strings.Contains(c.FileTemplate, "{ep}") {
		return errors.New("文件名模板必须包含 {ep}，否则不同集会互相覆盖")
	}
	if strings.ContainsAny(c.FileTemplate, `\/:*?"<>|`) {
		return errors.New(`文件名模板不能包含 \ / : * ? " < > |`)
	}
	if !strings.Contains(c.PathTemplate, "{title}") {
		return errors.New("目录模板必须包含 {title}，否则不同番会混在一起")
	}
	if strings.Contains(c.PathTemplate, "..") || strings.ContainsAny(c.PathTemplate, `:*?"<>|`) {
		return errors.New("目录模板里有不允许的字符")
	}
	if c.Root != "" && !filepath.IsAbs(c.Root) {
		return errors.New("保存位置要填完整路径，例如 D:\\追番")
	}
	if c.DayEnd < 24 || c.DayEnd > 30 {
		return errors.New("一天最早算到 24 点，最晚算到 30 点")
	}
	if c.AIWait < 10 || c.AIWait > 600 {
		return errors.New("AI 没反应的时间要在 10 到 600 秒之间")
	}
	names := map[string]bool{}
	for _, s := range c.AllSites() {
		if s.Name == "" || names[s.Name] {
			return errors.New("资源站的名称不能重复，也不能为空")
		}
		names[s.Name] = true
	}
	if c.WaitHours < 0 || c.WaitHours > 24*30 {
		return errors.New("等待主源的时间不合理")
	}
	if c.PollMinutes < 5 {
		return errors.New("检查间隔最少 5 分钟，太频繁会给资源站造成负担")
	}
	l := c.Subtitle.Look
	if l.ResX < 100 || l.ResY < 100 || l.Size <= 0 || l.Font == "" || strings.Contains(l.Font, ",") {
		return errors.New("字幕样式不完整")
	}
	if len(c.Order) == 0 {
		return errors.New("来源优先级不能为空")
	}
	return nil
}

// Store 负责读写设置文件。
type Store struct {
	mu   sync.RWMutex
	path string
	c    Config
}

// Open 读取设置，不存在时用默认值。
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "config.json"), c: Default()}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.c); err != nil {
		return nil, fmt.Errorf("设置文件 %s 损坏：%w", s.path, err)
	}
	// 1.x 的设置里没有这一项；那时设了密码就是在用浏览器访问，升级后保持不变。
	var raw map[string]json.RawMessage
	if _ = json.Unmarshal(b, &raw); raw["web"] == nil {
		s.c.Web = s.c.PasswordHash != ""
	}
	// 2.0 记的是打开的站，后来改成记关掉的，这样新增的站默认就会用上。
	if raw["sitesOff"] == nil && raw["sites"] != nil {
		var on []string
		_ = json.Unmarshal(raw["sites"], &on)
		for _, n := range []string{"AnimeGarden", "蜜柑计划", "Nyaa", "AniBT"} {
			if !slices.Contains(on, n) {
				s.c.SitesOff = append(s.c.SitesOff, n)
			}
		}
	}
	// 2.1 只能接入一个 AI。
	if raw["ais"] == nil && raw["llm"] != nil {
		var a AI
		if err := json.Unmarshal(raw["llm"], &a); err == nil && a.Kind != "" && (a.Key != "" || a.BaseURL != "") {
			a.ID = "1"
			s.c.AIs = []AI{a}
		}
	}
	return s, nil
}

// Get 返回当前设置的副本。
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.c.copy()
}

func (c Config) copy() Config {
	c.Order, c.Rippers, c.Groups, c.Block = slices.Clone(c.Order), slices.Clone(c.Rippers), slices.Clone(c.Groups), slices.Clone(c.Block)
	c.RippersNew, c.AIs, c.Accounts = slices.Clone(c.RippersNew), slices.Clone(c.AIs), slices.Clone(c.Accounts)
	c.SitesOff, c.Feeds, c.Subtitle.Channels = slices.Clone(c.SitesOff), slices.Clone(c.Feeds), slices.Clone(c.Subtitle.Channels)
	return c
}

// Update 在现有设置上改几项。
func (s *Store) Update(f func(*Config)) error {
	return s.Edit(func(c *Config) error { f(c); return nil })
}

// Edit 同 Update，f 返回错误时什么都不改。期间其他修改会排队，f 里不能再用 s。
func (s *Store) Edit(f func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.c.copy()
	if err := f(&c); err != nil {
		return err
	}
	return s.set(c)
}

// Set 检查并保存设置。
func (s *Store) Set(c Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set(c)
}

func (s *Store) set(c Config) error {
	if err := c.Check(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := WriteFile(s.path, b); err != nil {
		return err
	}
	s.c = c
	return nil
}

// WriteFile 先写临时文件再替换，断电也不会留下半个文件。
func WriteFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

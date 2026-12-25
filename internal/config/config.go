// Package config 保存程序设置。密码、密钥在 Windows 上用 DPAPI 加密后写盘。
package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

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
	Groups      []string `json:"groups"`
	Block       []string `json:"block"`
	Sites       []string `json:"sites"`
	WaitHours   float64  `json:"waitHours"`   // 主源超过多久没更新就启用备用源
	Upgrade     bool     `json:"upgrade"`     // 主源补发后换回主源
	PollMinutes int      `json:"pollMinutes"` // 平时的检查间隔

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

	LLM struct {
		Provider string `json:"provider"` // 服务商编号，见 llm.Providers
		Kind     string `json:"kind"`     // ""、claude、openai
		BaseURL  string `json:"baseUrl"`
		Key      Secret `json:"key"`
		Model    string `json:"model"`
		Vision   bool   `json:"vision"` // 这个模型能看图
	} `json:"llm"`

	Proxy struct {
		Mode string `json:"mode"` // system、none、custom
		URL  string `json:"url"`
	} `json:"proxy"`

	Notify struct {
		Telegram bool   `json:"telegram"`
		Webhook  string `json:"webhook"`
	} `json:"notify"`
}

// Default 返回默认设置。
func Default() Config {
	var c Config
	c.Port, c.LAN = 8686, true
	c.QB.URL, c.QB.User = "http://127.0.0.1:8080", "admin"
	c.PathTemplate, c.FileTemplate = "{year}-{month}/{title}", "{title} S{season}E{ep}"
	c.Order = []string{"CR", "B-Global", "Baha", picker.TierFansub}
	c.Groups = []string{"喵萌奶茶屋", "北宇治字幕组", "桜都字幕组", "LoliHouse", "绿茶字幕组"}
	c.Sites = append([]string(nil), source.Sites...)
	c.WaitHours, c.Upgrade, c.PollMinutes = 6, true, 15
	c.SeedRatio, c.SeedDays = 2, 7
	c.Subtitle.Enabled = true
	c.Subtitle.Look = ass.DefaultLook()
	c.Subtitle.Channels = []string{"anime_chinese_subtitles"}
	c.Proxy.Mode = "system"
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
	return s, nil
}

// Get 返回当前设置的副本。
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.c
	c.Order = append([]string(nil), c.Order...)
	c.Groups = append([]string(nil), c.Groups...)
	c.Block = append([]string(nil), c.Block...)
	c.Sites = append([]string(nil), c.Sites...)
	c.Subtitle.Channels = append([]string(nil), c.Subtitle.Channels...)
	return c
}

// Set 检查并保存设置。
func (s *Store) Set(c Config) error {
	if err := c.Check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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

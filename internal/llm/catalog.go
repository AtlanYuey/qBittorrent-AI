package llm

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// 目录由 tools/catalog.py 从 models.dev（MIT）生成。
//
//go:embed catalog.json.gz
var catalogGz []byte

// Provider 是一家 AI 服务商。
type Provider struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Base   string  `json:"base"`
	URL    string  `json:"url"` // 申请密钥的网页
	Top    bool    `json:"top"` // 常用
	Local  bool    `json:"local"`
	Models [][]any `json:"models,omitempty"` // 编号、名称、能否看图、发布日期
}

// Model 是一个可选的模型。
type Model struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Vision bool   `json:"vision"`
	Date   string `json:"date"`
	Best   bool   `json:"best"` // 推荐
}

var catalog = sync.OnceValue(func() []Provider {
	var l []Provider
	if z, err := gzip.NewReader(bytes.NewReader(catalogGz)); err == nil {
		b, _ := io.ReadAll(z)
		_ = json.Unmarshal(b, &l)
	}
	return l
})

// Providers 返回全部服务商，不含模型列表。
func Providers() []Provider {
	l := slices.Clone(catalog())
	for i := range l {
		l[i].Models = nil
	}
	return l
}

// ChatGPT 是用 ChatGPT 账号登录、使用会员额度的方式，不在按密钥接入的目录里。
var ChatGPT = Provider{ID: "chatgpt", Name: "ChatGPT", Kind: "chatgpt"}

// Find 按编号找服务商。
func Find(id string) (Provider, bool) {
	if id == ChatGPT.ID {
		return ChatGPT, true
	}
	for _, p := range catalog() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// ByBase 按接口地址找服务商，用于认出旧版本里手填的设置。
func ByBase(kind, base string) (Provider, bool) {
	norm := func(s string) string {
		return strings.TrimSuffix(strings.TrimRight(strings.ToLower(strings.TrimSpace(s)), "/"), "/v1")
	}
	if kind == "claude" && base == "" {
		return Find("anthropic")
	}
	for _, p := range catalog() {
		if base != "" && norm(p.Base) == norm(base) {
			return p, true
		}
	}
	return Provider{}, false
}

// Label 返回一项 AI 设置是哪一家，以及显示的名字。
func Label(provider, kind, base string) (id, name string) {
	p, ok := Find(provider)
	if !ok && provider == "" { // 旧版本里手填的
		p, ok = ByBase(kind, base)
	}
	if ok {
		return p.ID, p.Name
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return "custom", u.Host
	}
	return "custom", "自定义接口"
}

func (p Provider) models() []Model {
	var out []Model
	for _, m := range p.Models {
		if len(m) < 4 {
			continue
		}
		id, _ := m[0].(string)
		n, _ := m[1].(string)
		v, _ := m[2].(float64)
		d, _ := m[3].(string)
		out = append(out, Model{ID: id, Name: n, Vision: v == 1, Date: d})
	}
	return out
}

// 密钥的样子 → 服务商。只有一家用这种格式时才能确定；几家共用时只列出来让用户点，绝不拿密钥去挨家试。
var keyShapes = []struct {
	re  *regexp.Regexp
	ids []string
}{
	{regexp.MustCompile(`^sk-ant-`), []string{"anthropic"}},
	{regexp.MustCompile(`^sk-or-`), []string{"openrouter"}},
	{regexp.MustCompile(`^sk-(proj|svcacct|admin|None)-|T3BlbkFJ`), []string{"openai"}},
	{regexp.MustCompile(`^(AIza[\w-]{35}|AQ\.)`), []string{"google"}},
	{regexp.MustCompile(`^gsk_`), []string{"groq"}},
	{regexp.MustCompile(`^xai-`), []string{"xai"}},
	{regexp.MustCompile(`^pplx-`), []string{"perplexity"}},
	{regexp.MustCompile(`^nvapi-`), []string{"nvidia"}},
	{regexp.MustCompile(`^hf_`), []string{"huggingface"}},
	{regexp.MustCompile(`^csk-`), []string{"cerebras"}},
	{regexp.MustCompile(`^fw_`), []string{"fireworks-ai"}},
	{regexp.MustCompile(`^tgp_v1_`), []string{"togetherai"}},
	{regexp.MustCompile(`^(ghp_|github_pat_)`), []string{"github-models"}},
	{regexp.MustCompile(`^bce-v3/`), []string{"qianfan"}},
	{regexp.MustCompile(`^ms-[0-9a-f]{8}-`), []string{"modelscope"}},
	{regexp.MustCompile(`^cpk_`), []string{"chutes"}},
	{regexp.MustCompile(`^io-v2-`), []string{"io-net"}},
	{regexp.MustCompile(`^ark-`), []string{"volcengine"}},
	{regexp.MustCompile(`^sk_[\w-]{30,}$`), []string{"novita-ai"}},
	{regexp.MustCompile(`^(eyJ[\w-]+\.|sk-api-)`), []string{"minimax-cn", "minimax"}},
	{regexp.MustCompile(`^[0-9a-f]{32}\.[A-Za-z0-9]{16}$`), []string{"zhipuai", "zai"}},
	{regexp.MustCompile(`^[0-9a-f]{32}\.[A-Za-z0-9_-]{24}$`), []string{"ollama-cloud"}},
	{regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`), []string{"volcengine", "sambanova"}},
	{regexp.MustCompile(`^[A-Za-z0-9]{8,64}:[A-Za-z0-9]{8,64}$`), []string{"spark"}},
	{regexp.MustCompile(`^sk-[a-z]{48}$`), []string{"siliconflow-cn", "siliconflow"}},
	{regexp.MustCompile(`^sk-[0-9a-f]{32}$`), []string{"deepseek", "alibaba-cn", "alibaba"}},
	{regexp.MustCompile(`^sk-ws-`), []string{"alibaba-cn", "alibaba"}},
	{regexp.MustCompile(`^sk-[A-Za-z0-9]{48}$`), []string{"moonshotai-cn", "moonshotai", "aihubmix", "302ai", "tencent-hunyuan", "openai"}},
	{regexp.MustCompile(`^sk-`), []string{"deepseek", "alibaba-cn", "moonshotai-cn", "siliconflow-cn", "tencent-hunyuan", "openai", "aihubmix", "302ai"}},
	{regexp.MustCompile(`^[A-Za-z0-9]{32}$`), []string{"mistral", "sensenova"}},
	{regexp.MustCompile(`^[A-Za-z0-9]{40}$`), []string{"cohere"}},
	{regexp.MustCompile(`^[A-Za-z0-9]{64}$`), []string{"stepfun", "togetherai"}},
}

// Detect 按密钥的样子判断是哪家的。只有一个结果就是确定的。
func Detect(key string) []Provider {
	key = strings.TrimSpace(key)
	var out []Provider
	for _, s := range keyShapes {
		if s.re.MatchString(key) {
			for _, id := range s.ids {
				if p, ok := Find(id); ok {
					p.Models = nil
					out = append(out, p)
				}
			}
			return out
		}
	}
	return out
}

var (
	reNotChat = regexp.MustCompile(`(?i)live|realtime|audio|voice|tts|speech|transcri|whisper|embed|bge-|rerank|moderat|guard|image|imagen|lyria|veo|sora|dall-e|video|wanx?\d|flux|stable-diffusion|kolors|cogview|cogvideo|seedream|seedance|seededit|text2|t2v|i2v|-ocr|asr|similarity|babbage|davinci|deep-research|computer-use|aqa`)
	reSees    = regexp.MustCompile(`(?i)vl\b|vl-|-vl|vision|visual|omni|gpt-4o|gpt-4\.1|gpt-[5-9]|\bo[134]\b|claude|gemini|llava|pixtral|internvl|minicpm-v|glm-[\d.]+v|gemma-?[3-9]|llama-?4|grok-[4-9]|kimi-(k2\.[5-9]|k[3-9]|latest)`)
	reLesser  = regexp.MustCompile(`(?i)nano|tiny|lite|mini|small|\b[1-9]b\b|1[0-4]b|preview|exp|beta|spot|flex|free|thinking|code|math|roleplay|character|search`)
)

// List 列出一家服务商现在能用的全部对话模型，推荐的排在最前面。它会用密钥访问这家服务商，所以也顺便验证了密钥。
func List(ctx context.Context, p Provider, base, key string) ([]Model, error) {
	if base == "" {
		base = p.Base
	}
	known := map[string]Model{}
	for _, m := range p.models() {
		known[strings.ToLower(m.ID)] = m
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	live, err := fetchModels(ctx, p.Kind, base, key)
	var out []Model
	if err != nil {
		var fatal fatalErr
		if errors.As(err, &fatal) || len(known) == 0 {
			return nil, err
		}
		out = p.models() // 有的服务商不提供列表，用内置目录
	}
	for _, m := range live {
		if k, ok := known[strings.ToLower(m.ID)]; ok {
			k.ID, k.Vision = m.ID, k.Vision || m.Vision
			m = k
		} else if reNotChat.MatchString(m.ID) {
			continue
		} else if !m.Vision {
			m.Vision = reSees.MatchString(m.ID)
		}
		if m.Name == "" {
			m.Name = m.ID
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, errors.New("这家服务商没有返回可用的模型")
	}
	rank(out)
	return out, nil
}

// rank 把能看图、较新、完整版的模型排在前面，并标出推荐的三个。
func rank(l []Model) {
	newest := ""
	for _, m := range l {
		newest = max(newest, m.Date)
	}
	recent := ""
	if t, err := time.Parse("2006-01-02", newest); err == nil {
		recent = t.AddDate(0, -8, 0).Format("2006-01-02")
	}
	score := func(m Model) int {
		n := 0
		if m.ID == "claude-opus-5-6" {
			n += 100
		}
		if m.Vision {
			n += 4
		}
		if m.Date != "" && m.Date >= recent {
			n += 3
		}
		if !reLesser.MatchString(m.ID) {
			n += 2
		}
		return n
	}
	sort.SliceStable(l, func(a, b int) bool {
		if x, y := score(l[a]), score(l[b]); x != y {
			return x > y
		}
		if l[a].Date != l[b].Date {
			return l[a].Date > l[b].Date
		}
		return l[a].ID < l[b].ID
	})
	for i := range l {
		l[i].Best = i < 3
	}
}

type fatalErr struct{ error }

func fetchModels(ctx context.Context, kind, base, key string) ([]Model, error) {
	u := strings.TrimRight(base, "/") + "/models"
	if kind == "claude" {
		u = strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1") + "/v1/models?limit=1000"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fatalErr{errors.New("接口地址不对")}
	}
	Client{Kind: kind, Key: key}.auth(req)
	resp, err := netx.Client.Do(req)
	if err != nil {
		return nil, fatalErr{netx.Friendly(req.URL.Host, err)}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fatalErr{netx.Friendly(req.URL.Host, err)}
	}
	switch c := resp.StatusCode; {
	case c == 401 || c == 403 || c == 400 && reKey.Match(b):
		return nil, fatalErr{errors.New("密钥不对，或者不是这一家的密钥")}
	case c/100 != 2:
		return nil, statusErr(c, "", errText(b), resp.Header)
	}
	type item struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		DisplayName  string `json:"display_name"`
		Architecture struct {
			Input  []string `json:"input_modalities"`
			Output []string `json:"output_modalities"`
		} `json:"architecture"`
		Capabilities json.RawMessage `json:"capabilities"`
	}
	var r struct {
		Data []item `json:"data"`
	}
	if json.Unmarshal(b, &r) != nil || r.Data == nil {
		_ = json.Unmarshal(b, &r.Data) // 有的直接返回数组
	}
	if len(r.Data) == 0 {
		return nil, errors.New("没有读到模型列表")
	}
	var out []Model
	for _, x := range r.Data {
		if x.ID == "" || len(x.Architecture.Output) > 0 && !slices.Contains(x.Architecture.Output, "text") {
			continue
		}
		m := Model{ID: strings.TrimPrefix(x.ID, "models/"), Name: x.DisplayName, Vision: slices.Contains(x.Architecture.Input, "image")}
		if m.Name == "" && x.Name != x.ID {
			m.Name = x.Name
		}
		var caps struct {
			Image struct {
				Supported bool `json:"supported"`
			} `json:"image_input"`
		}
		if json.Unmarshal(x.Capabilities, &caps) == nil && caps.Image.Supported {
			m.Vision = true
		}
		out = append(out, m)
	}
	return out, nil
}

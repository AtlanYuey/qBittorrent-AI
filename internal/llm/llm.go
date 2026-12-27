// Package llm 调用用户自己配置的大模型。没有配置时程序照常工作。
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// Client 是一个已配置的模型。
type Client struct {
	ID, Name                  string // 在设置里的编号和显示的名字
	Kind, BaseURL, Key, Model string
	Vision                    bool // 能不能看图
	quick                     bool // 后面还有别的可换，出错时不在原地重试

	// Token 给出登录 ChatGPT 账号得到的令牌。old 是刚被拒绝的那个，要换新的；平时为空。
	Token func(ctx context.Context, old string) (string, error)
}

// Turn 是对话里的一句。Images 是 JPEG 数据。
type Turn struct {
	User   bool
	Text   string
	Images [][]byte
}

// JSON 让模型按 schema 返回 JSON，并解析到 out。
func (c Client) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	text, err := c.Talk(ctx, system, []Turn{{User: true, Text: user}}, schema, nil)
	if err != nil {
		return err
	}
	return Decode(text, out)
}

// Decode 从模型的回答里取出 JSON。
func Decode(text string, out any) error {
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j < i {
		return errors.New("AI 返回的内容不是 JSON")
	}
	if err := json.Unmarshal([]byte(text[i:j+1]), out); err != nil {
		return fmt.Errorf("AI 返回的 JSON 无法解析：%w", err)
	}
	return nil
}

// Talk 发送对话并返回完整回答。schema 不为空时要求回答是符合它的 JSON；onText 会随着回答变长反复收到目前为止的全文。
func (c Client) Talk(ctx context.Context, system string, turns []Turn, schema map[string]any, onText func(string)) (string, error) {
	if onText == nil {
		onText = func(string) {}
	}
	switch c.Kind {
	case "claude":
		return c.claude(ctx, system, turns, schema, onText)
	case "openai":
		return c.openai(ctx, system, turns, schema, onText)
	case "chatgpt":
		return c.chatgpt(ctx, system, turns, schema, onText)
	}
	return "", errors.New("还没有配置 AI")
}

func (c Client) sdk() anthropic.Client {
	opts := []option.RequestOption{option.WithAPIKey(c.Key), option.WithHTTPClient(slow)}
	if c.quick {
		opts = append(opts, option.WithMaxRetries(0))
	}
	if c.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(strings.TrimSuffix(strings.TrimRight(c.BaseURL, "/"), "/v1")))
	}
	return anthropic.NewClient(opts...)
}

func claudeErr(err error, model string) error {
	var e *anthropic.Error
	if errors.As(err, &e) {
		var h http.Header
		if e.Response != nil {
			h = e.Response.Header
		}
		return statusErr(e.StatusCode, model, e.Message, h)
	}
	return down("AI 服务", err)
}

// down 表示网络不通或连接断了。
func down(host string, err error) error {
	return &Error{Kind: Down, Msg: netx.Friendly(host, err).Error()}
}

var reKey = regexp.MustCompile(`(?i)api.?key`)

func statusErr(code int, model, detail string, h http.Header) error {
	low := strings.ToLower(detail)
	switch {
	case code == 401 || code == 403 || code == 400 && reKey.MatchString(detail):
		return &Error{Kind: Fix, Msg: "密钥无效，或者没有这个模型的权限"}
	case code == 402 || strings.Contains(low, "insufficient") || strings.Contains(low, "balance"):
		return &Error{Kind: Fix, Msg: "账户余额不足"}
	case code == 404 && model != "":
		return &Error{Kind: Fix, Msg: "找不到模型 " + model + "，请换一个"}
	case code == 413:
		return errors.New("图片太大，AI 服务不接收")
	case code == 429:
		return &Error{Kind: Down, Msg: "请求太频繁或额度用完了", Wait: netx.RetryAfter(h)}
	case code == 408 || code >= 500:
		return &Error{Kind: Down, Msg: fmt.Sprintf("服务暂时出错（HTTP %d）", code), Wait: netx.RetryAfter(h)}
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		if r := []rune(detail); len(r) > 160 {
			detail = string(r[:160]) + "…"
		}
		return fmt.Errorf("AI 返回 HTTP %d：%s", code, detail)
	}
	return fmt.Errorf("AI 返回 HTTP %d", code)
}

func (c Client) claude(ctx context.Context, system string, turns []Turn, schema map[string]any, onText func(string)) (string, error) {
	model := c.Model
	if model == "" {
		model = "claude-opus-5-6"
	}
	var msgs []anthropic.MessageParam
	for _, t := range turns {
		if !t.User {
			msgs = append(msgs, anthropic.NewAssistantMessage(anthropic.NewTextBlock(t.Text)))
			continue
		}
		var b []anthropic.ContentBlockParamUnion
		for _, im := range t.Images {
			b = append(b, anthropic.NewImageBlockBase64("image/jpeg", base64.StdEncoding.EncodeToString(im)))
		}
		msgs = append(msgs, anthropic.NewUserMessage(append(b, anthropic.NewTextBlock(t.Text))...))
	}
	p := anthropic.MessageNewParams{Model: model, MaxTokens: 16000, System: []anthropic.TextBlockParam{{Text: system}}, Messages: msgs}
	if schema != nil {
		p.OutputConfig = anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: schema}}
	}
	cl := c.sdk()
	st := cl.Messages.NewStreaming(ctx, p)
	defer st.Close()
	var full anthropic.Message
	var text strings.Builder
	for st.Next() {
		ev := st.Current()
		if err := full.Accumulate(ev); err != nil {
			return "", fmt.Errorf("AI 的回答无法解析：%w", err)
		}
		if d, ok := ev.AsAny().(anthropic.ContentBlockDeltaEvent); ok {
			if x, ok := d.Delta.AsAny().(anthropic.TextDelta); ok && x.Text != "" {
				text.WriteString(x.Text)
				onText(text.String())
			}
		}
	}
	if err := st.Err(); err != nil {
		return "", claudeErr(err, model)
	}
	switch s := string(full.StopReason); s {
	case "end_turn", "stop_sequence":
	case "refusal":
		return "", errors.New("AI 拒绝了这个请求，换个说法或换一张图试试")
	case "max_tokens":
		return "", errors.New("内容太多，AI 没能一次说完，请分几次发")
	default:
		return "", fmt.Errorf("AI 没有给出完整回答（%s）", s)
	}
	if text.Len() == 0 {
		return "", errors.New("AI 没有返回内容")
	}
	return text.String(), nil
}

var reThink = regexp.MustCompile(`(?s)<think>.*?(</think>|$)`)

// ask 在提示词里写明要的 JSON 格式。
func ask(system string, schema map[string]any) string {
	if schema == nil {
		return system
	}
	b, _ := json.Marshal(schema)
	return system + "\n只输出一个 JSON 对象，不要写其他内容，符合这个 JSON Schema：" + string(b)
}

// openai 兼容绝大多数服务商采用的同一种格式。
func (c Client) openai(ctx context.Context, system string, turns []Turn, schema map[string]any, onText func(string)) (string, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return "", errors.New("还没有选 AI 服务商")
	}
	if c.Model == "" {
		return "", errors.New("还没有选 AI 模型")
	}
	system = ask(system, schema)
	msgs := []map[string]any{{"role": "system", "content": system}}
	for _, t := range turns {
		role := "assistant"
		if t.User {
			role = "user"
		}
		if len(t.Images) == 0 {
			msgs = append(msgs, map[string]any{"role": role, "content": t.Text})
			continue
		}
		var parts []map[string]any
		for _, im := range t.Images {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(im)}})
		}
		msgs = append(msgs, map[string]any{"role": role, "content": append(parts, map[string]any{"type": "text", "text": t.Text})})
	}
	body := map[string]any{"model": c.Model, "messages": msgs, "stream": true}
	if schema != nil {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	text, code, err := c.stream(ctx, base+"/chat/completions", body, onText)
	// 有的服务不认识 JSON 模式，去掉再试一次；提示词里已经写明了格式。
	if (code == 400 || code == 422) && schema != nil {
		delete(body, "response_format")
		if t, _, e := c.stream(ctx, base+"/chat/completions", body, onText); e == nil {
			return t, nil
		}
	}
	return text, err
}

func (c Client) auth(r *http.Request) {
	r.Header.Set("User-Agent", netx.UserAgent)
	if c.Kind == "claude" {
		r.Header.Set("x-api-key", c.Key)
		r.Header.Set("anthropic-version", "2023-06-01")
	} else if c.Key != "" {
		r.Header.Set("Authorization", "Bearer "+c.Key)
	}
}

func (c Client) stream(ctx context.Context, u string, body map[string]any, onText func(string)) (string, int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return "", 0, errors.New("AI 接口地址不对")
	}
	c.auth(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := slow.Do(req)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return "", 0, ctx.Err()
		}
		return "", 0, down(req.URL.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		d, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return "", resp.StatusCode, statusErr(resp.StatusCode, c.Model, errText(d), resp.Header)
	}
	type chunk struct {
		Choices []struct {
			Delta, Message struct {
				Content string `json:"content"`
			}
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Error json.RawMessage `json:"error"`
	}
	var all strings.Builder
	finish := ""
	take := func(raw []byte) error {
		var x chunk
		if json.Unmarshal(raw, &x) != nil {
			return nil
		}
		if len(x.Error) > 0 && string(x.Error) != "null" {
			return &Error{Kind: Down, Msg: "服务返回错误：" + errText(raw)}
		}
		for _, ch := range x.Choices {
			if ch.FinishReason != "" {
				finish = ch.FinishReason
			}
			if t := ch.Delta.Content + ch.Message.Content; t != "" {
				all.WriteString(t)
				onText(strings.TrimSpace(reThink.ReplaceAllString(all.String(), "")))
			}
		}
		return nil
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "json") { // 不支持逐字返回的服务
		d, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return "", 0, down(req.URL.Host, err)
		}
		if err := take(d); err != nil {
			return "", 0, err
		}
	} else {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			d, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:"))
			if !ok {
				continue
			}
			if d = bytes.TrimSpace(d); string(d) == "[DONE]" {
				break
			}
			if err := take(d); err != nil {
				return "", 0, err
			}
		}
		if err := sc.Err(); err != nil {
			if ctx.Err() == context.Canceled {
				return "", 0, ctx.Err()
			}
			return "", 0, down(req.URL.Host, err)
		}
	}
	text := strings.TrimSpace(reThink.ReplaceAllString(all.String(), ""))
	switch {
	case finish == "length":
		return "", 0, errors.New("内容太多，AI 没能一次说完，请分几次发，或换一个模型")
	case finish == "content_filter" && text == "":
		return "", 0, errors.New("AI 拒绝了这个请求，换个说法或换一张图试试")
	case text == "":
		return "", 0, errors.New("AI 没有返回内容")
	}
	return text, 0, nil
}

// errText 从错误回复里取出人能看懂的那句话。
func errText(b []byte) string {
	var x struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &x) == nil {
		switch v := x.Error.(type) {
		case string:
			return v
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				return m
			}
		}
		if x.Message != "" {
			return x.Message
		}
	}
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("<")) {
		return ""
	}
	return string(b)
}

// Partial 从还没写完的 JSON 里取出 key 对应的字符串，用来边收边显示。
func Partial(text, key string) string {
	i := strings.Index(text, `"`+key+`"`)
	if i < 0 {
		return ""
	}
	s := strings.TrimLeft(text[i+len(key)+2:], " \t\r\n:")
	if !strings.HasPrefix(s, `"`) {
		return ""
	}
	end := len(s)
	for j := 1; j < len(s); j++ {
		if s[j] == '\\' {
			j++
		} else if s[j] == '"' {
			end = j
			break
		}
	}
	s = s[1:end]
	// 末尾可能停在转义符中间，往回退到能解析为止。
	for cut := 0; cut <= 12 && cut <= len(s); cut++ {
		var out string
		if json.Unmarshal([]byte(`"`+strings.ToValidUTF8(s[:len(s)-cut], "")+`"`), &out) == nil {
			return strings.TrimRight(out, "\ufffd")
		}
	}
	return ""
}

// Object 生成一个所有字段都必填的 JSON Schema 对象。
func Object(props map[string]any, order ...string) map[string]any {
	req := order
	if len(req) == 0 {
		for k := range props {
			req = append(req, k)
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}

// Array 生成数组的 Schema。
func Array(item any) map[string]any { return map[string]any{"type": "array", "items": item} }

// Str 是字符串的 Schema。
var Str = map[string]any{"type": "string"}

// Names 让模型给出一部番可能的其他写法，用于搜不到时再试。
func (g Group) Names(ctx context.Context, name string) ([]string, error) {
	var r struct {
		Names []string `json:"names"`
	}
	err := g.JSON(ctx, "用户给出一部动画的名字，可能是俗称、错字或简称。列出最多 5 个它的正式名称写法（简体中文、日文原名、罗马音），最可能的放前面。不认识就返回空数组。",
		name, Object(map[string]any{"names": Array(Str)}), &r)
	return r.Names, err
}

// SameShow 从候选标题里挑出和 names 是同一部番的那个，没有则返回空。
func (g Group) SameShow(ctx context.Context, names, titles []string) (string, error) {
	var r struct {
		Title string `json:"title"`
	}
	err := g.JSON(ctx, "同一部动画在不同平台的中文译名可能不同。从候选标题里找出与给定动画是同一部、同一季的一个，原样返回；没有把握就返回空字符串。",
		"动画："+strings.Join(names, " / ")+"\n候选：\n"+strings.Join(titles, "\n"), Object(map[string]any{"title": Str}), &r)
	for _, t := range titles {
		if t == r.Title {
			return t, err
		}
	}
	return "", err
}

// Ping 测试配置是否可用。
func (c Client) Ping(ctx context.Context) error {
	var r struct {
		OK bool `json:"ok"`
	}
	return c.JSON(ctx, "这是连接测试。", "请返回 ok=true", Object(map[string]any{"ok": map[string]any{"type": "boolean"}}), &r)
}

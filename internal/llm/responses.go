package llm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// 用 ChatGPT 账号登录后走的接口，用量算在用户自己的 ChatGPT 套餐里。
// 要求见 https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations ：
// 必须 store=false、stream=true，历史每次都带上，不能写 role 为 system 的消息。

// Relogin 表示要重新登录 ChatGPT 账号。
func Relogin(why string) error { return &Error{Kind: Fix, Msg: why + "，请重新登录 ChatGPT"} }

func (c Client) chatgpt(ctx context.Context, system string, turns []Turn, schema map[string]any, onText func(string)) (string, error) {
	if c.Token == nil {
		return "", Relogin("还没有登录")
	}
	if c.Model == "" {
		return "", errors.New("还没有选 AI 模型")
	}
	var input []map[string]any
	for _, t := range turns {
		role := "assistant"
		if t.User {
			role = "user"
		}
		if len(t.Images) == 0 {
			input = append(input, map[string]any{"role": role, "content": t.Text})
			continue
		}
		var parts []map[string]any
		for _, im := range t.Images {
			parts = append(parts, map[string]any{"type": "input_image", "image_url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(im)})
		}
		input = append(input, map[string]any{"role": role, "content": append(parts, map[string]any{"type": "input_text", "text": t.Text})})
	}
	body := map[string]any{"model": c.Model, "instructions": ask(system, schema), "input": input, "store": false, "stream": true}
	if schema != nil {
		body["text"] = map[string]any{"format": map[string]any{"type": "json_schema", "name": "answer", "schema": schema, "strict": true}}
	}
	text, code, err := c.respond(ctx, body, onText)
	// 模型不支持固定格式时去掉再试一次；提示词里已经写明了格式。
	if code == 400 && schema != nil {
		delete(body, "text")
		if t, _, e := c.respond(ctx, body, onText); e == nil {
			return t, nil
		}
	}
	return text, err
}

// signed 带上令牌发请求；令牌被拒绝时换新的再试一次。
func (c Client) signed(ctx context.Context, h *http.Client, method, path string, body []byte) (*http.Response, error) {
	old := ""
	for {
		tok, err := c.Token(ctx, old)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("User-Agent", netx.UserAgent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := h.Do(req)
		if err != nil {
			if ctx.Err() == context.Canceled {
				return nil, ctx.Err()
			}
			return nil, down(req.URL.Host, err)
		}
		if resp.StatusCode != 401 || old != "" {
			return resp, nil
		}
		resp.Body.Close()
		old = tok
	}
}

func (c Client) respond(ctx context.Context, body map[string]any, onText func(string)) (string, int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return "", 0, err
	}
	resp, err := c.signed(ctx, slow, http.MethodPost, "/responses", b)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		d, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return "", resp.StatusCode, planErr(resp.StatusCode, c.Model, d, resp.Header)
	}
	var all strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		d, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		var ev struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Response struct {
				Error      json.RawMessage `json:"error"`
				Incomplete struct {
					Reason string `json:"reason"`
				} `json:"incomplete_details"`
				Output []struct {
					Content []struct{ Type, Text string } `json:"content"`
				} `json:"output"`
			} `json:"response"`
		}
		if json.Unmarshal(bytes.TrimSpace(d), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.output_text.delta":
			all.WriteString(ev.Delta)
			onText(all.String())
		case "response.completed":
			text := strings.TrimSpace(all.String())
			for _, o := range ev.Response.Output {
				for _, x := range o.Content {
					if x.Type == "refusal" && text == "" {
						return "", 0, errors.New("AI 拒绝了这个请求，换个说法或换一张图试试")
					}
					if x.Type == "output_text" && all.Len() == 0 {
						text += x.Text
					}
				}
			}
			if text == "" {
				return "", 0, errors.New("AI 没有返回内容")
			}
			return text, 0, nil
		case "response.incomplete":
			if ev.Response.Incomplete.Reason == "content_filter" {
				return "", 0, errors.New("AI 拒绝了这个请求，换个说法或换一张图试试")
			}
			return "", 0, errors.New("内容太多，AI 没能一次说完，请分几次发，或换一个模型")
		case "response.failed":
			return "", 0, planErr(0, c.Model, []byte(`{"error":`+cmp.Or(string(ev.Response.Error), "null")+`}`), nil)
		case "error":
			return "", 0, planErr(0, c.Model, d, nil)
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() == context.Canceled {
			return "", 0, ctx.Err()
		}
		return "", 0, down("api.openai.com", err)
	}
	return "", 0, &Error{Kind: Down, Msg: "回答到一半断开了"}
}

// planErr 说明使用 ChatGPT 套餐时出的错。code 为 0 表示错误是在回答途中收到的。
// 见 https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery
func planErr(code int, model string, body []byte, h http.Header) error {
	var x struct {
		Code   string `json:"code"`
		Detail any    `json:"detail"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &x)
	detail := errText(body)
	if s, ok := x.Detail.(string); ok {
		detail = s
	} else if strings.HasPrefix(detail, "{") { // 没有说明文字
		detail = ""
	}
	wait := netx.RetryAfter(h)
	switch id := cmp.Or(x.Error.Code, x.Code); {
	case id == "subscription_sharing_usage_limit_exceeded":
		if wait == 0 {
			wait = 30 * time.Minute
		}
		return &Error{Kind: Down, Msg: "套餐用量到上限了，可以到 ChatGPT 的“设置 → 用量”里查看或调整", Wait: wait}
	case id == "subscription_sharing_user_not_eligible":
		return &Error{Kind: Fix, Msg: "这个 ChatGPT 账号不能把套餐额度用在其他程序里，需要 Go、Plus、Pro 或 Business"}
	case id == "subscription_sharing_usage_unavailable" || id == "subscription_sharing_user_unavailable":
		return &Error{Kind: Down, Msg: "OpenAI 暂时查不到套餐用量", Wait: wait}
	case strings.HasPrefix(id, "chatpass_v2_"):
		return Relogin("没有允许使用 ChatGPT 套餐")
	case id == "subscription_sharing_invalid_user" || code == 401:
		return Relogin("登录失效了")
	case code == 403:
		msg := "OpenAI 拒绝了请求，可能是代理所在的地区不支持"
		if detail != "" {
			msg += "（" + clip(detail, 120) + "）"
		}
		return &Error{Kind: Fix, Msg: msg}
	case code == 0 && slices.Contains([]string{"rate_limit_exceeded", "server_error", "server_is_overloaded", "slow_down", ""}, id):
		return &Error{Kind: Down, Msg: "服务返回错误：" + cmp.Or(clip(detail, 120), "没有说明原因")}
	case code == 0:
		return fmt.Errorf("服务返回错误：%s", cmp.Or(clip(detail, 160), id))
	}
	return statusErr(code, model, detail, h)
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// PlanModels 列出这个 ChatGPT 账号能用的模型，保持 OpenAI 给的顺序。
func (c Client) PlanModels(ctx context.Context) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resp, err := c.signed(ctx, netx.Client, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, down("api.openai.com", err)
	}
	if resp.StatusCode/100 != 2 {
		return nil, planErr(resp.StatusCode, "", b, resp.Header)
	}
	var r struct {
		Models []struct {
			Slug       string   `json:"slug"`
			Name       string   `json:"display_name"`
			Visibility string   `json:"visibility"`
			Input      []string `json:"input_modalities"`
		} `json:"models"`
	}
	_ = json.Unmarshal(b, &r)
	var out []Model
	for _, m := range r.Models {
		if m.Slug == "" || m.Visibility != "list" {
			continue
		}
		see := reSees.MatchString(m.Slug)
		if m.Input != nil {
			see = slices.Contains(m.Input, "image")
		}
		out = append(out, Model{ID: m.Slug, Name: cmp.Or(m.Name, m.Slug), Vision: see, Best: len(out) == 0})
	}
	if len(out) == 0 {
		return nil, errors.New("这个 ChatGPT 账号没有可用的模型")
	}
	return out, nil
}

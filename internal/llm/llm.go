// Package llm 调用用户自己配置的大模型。没有配置时程序照常工作。
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// Client 是一个已配置的模型。
type Client struct{ Kind, BaseURL, Key, Model string }

// Enabled 表示已配置。
func (c Client) Enabled() bool { return c.Kind != "" && (c.Key != "" || c.BaseURL != "") }

// JSON 让模型按 schema 返回 JSON，并解析到 out。
func (c Client) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var text string
	var err error
	switch c.Kind {
	case "claude":
		text, err = c.claude(ctx, system, user, schema)
	case "openai":
		text, err = c.openai(ctx, system, user, schema)
	default:
		return errors.New("还没有配置 AI")
	}
	if err != nil {
		return err
	}
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j < i {
		return errors.New("AI 返回的内容不是 JSON")
	}
	if err := json.Unmarshal([]byte(text[i:j+1]), out); err != nil {
		return fmt.Errorf("AI 返回的 JSON 无法解析：%w", err)
	}
	return nil
}

func (c Client) claude(ctx context.Context, system, user string, schema map[string]any) (string, error) {
	opts := []option.RequestOption{option.WithAPIKey(c.Key), option.WithHTTPClient(netx.Client)}
	if c.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(c.BaseURL))
	}
	model := c.Model
	if model == "" {
		model = "claude-opus-5-6"
	}
	cl := anthropic.NewClient(opts...)
	r, err := cl.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: 8000,
		System:    []anthropic.TextBlockParam{{Text: system}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(user))},
		OutputConfig: anthropic.OutputConfigParam{
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	})
	if err != nil {
		var e *anthropic.Error
		if errors.As(err, &e) {
			switch e.StatusCode {
			case 401, 403:
				return "", errors.New("AI 密钥无效或没有权限")
			case 404:
				return "", fmt.Errorf("找不到模型 %s", model)
			case 429:
				return "", errors.New("AI 请求太频繁或余额不足")
			}
			return "", fmt.Errorf("AI 返回 HTTP %d", e.StatusCode)
		}
		return "", fmt.Errorf("连接 AI 失败：%w", err)
	}
	if s := string(r.StopReason); s != "end_turn" {
		return "", fmt.Errorf("AI 没有给出完整回答（%s）", s)
	}
	for _, b := range r.Content {
		if t, ok := b.AsAny().(anthropic.TextBlock); ok {
			return t.Text, nil
		}
	}
	return "", errors.New("AI 没有返回内容")
}

// openai 兼容 DeepSeek、通义、Ollama 等采用同一格式的服务。
func (c Client) openai(ctx context.Context, system, user string, schema map[string]any) (string, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return "", errors.New("请填写 AI 接口地址")
	}
	if c.Model == "" {
		return "", errors.New("请填写模型名")
	}
	sb, _ := json.Marshal(schema)
	h := map[string]string{}
	if c.Key != "" {
		h["Authorization"] = "Bearer " + c.Key
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	err := netx.PostJSON(ctx, base+"/chat/completions", h, map[string]any{
		"model": c.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system + "\n只输出一个 JSON 对象，符合这个 JSON Schema：" + string(sb)},
			{"role": "user", "content": user},
		},
		"response_format": map[string]string{"type": "json_object"},
	}, &r)
	if err != nil {
		return "", err
	}
	if len(r.Choices) == 0 {
		return "", errors.New("AI 没有返回内容")
	}
	return r.Choices[0].Message.Content, nil
}

func object(props map[string]any) map[string]any {
	var req []string
	for k := range props {
		req = append(req, k)
	}
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}

var str = map[string]any{"type": "string"}

// Intent 是对一句话的理解。
type Intent struct {
	Action string `json:"action"` // add、status、switch、pause、resume、check、subtitle、other
	Title  string `json:"title"`
	Source string `json:"source"`
	Reply  string `json:"reply"`
}

// Understand 理解用户的一句话。
func (c Client) Understand(ctx context.Context, text string, shows []string) (Intent, error) {
	var in Intent
	err := c.JSON(ctx, `你是追番助手的指令解析器。把用户的话归为一种动作：
add=想追一部新番；status=问某部或全部番的进度；switch=给在追的番换来源或字幕组；pause=暂停；resume=继续；check=立刻检查更新；subtitle=重新找字幕；other=其他。
title 填番名：在追列表里有的用列表里的原名，没有的填你认为的正式中文名，没提到就留空。
source 只在 switch 时填用户想要的来源或组名（如 CR、B-Global、Baha、桜都字幕组）。
reply 只在 other 时用一句中文回答或反问，其他动作留空。`,
		"在追列表："+strings.Join(shows, "、")+"\n用户说："+text,
		object(map[string]any{"action": map[string]any{"type": "string", "enum": []string{"add", "status", "switch", "pause", "resume", "check", "subtitle", "other"}}, "title": str, "source": str, "reply": str}), &in)
	return in, err
}

// Names 让模型给出一部番可能的其他写法，用于搜不到时再试。
func (c Client) Names(ctx context.Context, name string) ([]string, error) {
	var r struct {
		Names []string `json:"names"`
	}
	err := c.JSON(ctx, "用户给出一部动画的名字，可能是俗称、错字或简称。列出最多 5 个它的正式名称写法（简体中文、日文原名、罗马音），最可能的放前面。不认识就返回空数组。",
		name, object(map[string]any{"names": map[string]any{"type": "array", "items": str}}), &r)
	return r.Names, err
}

// SameShow 从候选标题里挑出和 names 是同一部番的那个，没有则返回空。
func (c Client) SameShow(ctx context.Context, names, titles []string) (string, error) {
	var r struct {
		Title string `json:"title"`
	}
	err := c.JSON(ctx, "同一部动画在不同平台的中文译名可能不同。从候选标题里找出与给定动画是同一部、同一季的一个，原样返回；没有把握就返回空字符串。",
		"动画："+strings.Join(names, " / ")+"\n候选：\n"+strings.Join(titles, "\n"), object(map[string]any{"title": str}), &r)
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
	return c.JSON(ctx, "这是连接测试。", "请返回 ok=true", object(map[string]any{"ok": map[string]any{"type": "boolean"}}), &r)
}

package web

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/engine"
	"github.com/AtlanYuey/qBittorrent-AI/internal/llm"
)

type register func(pattern string, open bool, h handler)

var done = map[string]bool{"ok": true}

// chatRoutes 是对话相关的接口。
func (s *Server) chatRoutes(api register) {
	c := s.eng.Chat
	api("GET /api/chat", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		e, v, l := c.Since(0, 0)
		return map[string]any{"epoch": e, "rev": v, "messages": l}, nil
	})
	api("GET /api/chat/template", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]string{"text": engine.Template}, nil
	})
	api("GET /api/chat/image", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		b, err := c.Image(r.URL.Query().Get("id"), r.URL.Query().Get("s") != "")
		if err != nil {
			return nil, apiError{404, "图片已经不在了"}
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=2592000")
		_, _ = w.Write(b)
		return nil, nil
	})
	api("POST /api/chat/image", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, bad("图片太大，请控制在 40 MB 以内")
		}
		id, err := c.PutImage(b)
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		return map[string]string{"id": id}, nil
	})
	api("POST /api/chat", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			Text   string
			Images []string
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		id, err := c.Send(in.Text, in.Images)
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		return map[string]int64{"id": id}, nil
	})
	api("POST /api/chat/{act}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			ID            int64
			Item, Subject int
			Items         []int
			Yes, Files    bool
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		var err error
		switch r.PathValue("act") {
		case "pick":
			err = c.Pick(in.ID, in.Item, in.Subject)
		case "add":
			err = c.Add(in.ID, in.Items)
		case "confirm":
			err = c.Confirm(r.Context(), in.ID, in.Item, in.Yes, in.Files)
		case "clear":
			c.Clear()
		case "stop":
			c.Stop()
		default:
			return nil, apiError{404, "没有这个操作"}
		}
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		return done, nil
	})
}

// aiRoutes 是选 AI 服务商和模型的接口。
func (s *Server) aiRoutes(api register) {
	type input struct {
		Provider, Key, Base, Model string
		Vision                     bool
	}
	// 没有重新填密钥时，只有服务商和地址都没变才沿用保存过的，免得把密钥发给别的服务。
	resolve := func(in *input) (llm.Provider, error) {
		in.Key, in.Base = strings.TrimSpace(in.Key), strings.TrimSpace(in.Base)
		p, ok := llm.Find(in.Provider)
		if in.Provider == "custom" {
			p, ok = llm.Provider{ID: "custom", Name: "自定义接口", Kind: "openai", Base: in.Base}, true
			if !strings.HasPrefix(in.Base, "http://") && !strings.HasPrefix(in.Base, "https://") {
				return p, bad("接口地址要以 http:// 或 https:// 开头")
			}
		}
		if !ok {
			return p, bad("没有这家服务商")
		}
		if in.Base == "" {
			in.Base = p.Base
		}
		c := s.cfg.Get().LLM
		if in.Key == "" && c.Key != "" {
			was, _ := llm.ByBase(c.Kind, c.BaseURL)
			if c.Provider == p.ID && (c.BaseURL == in.Base || c.BaseURL == "") || c.Provider == "" && was.ID == p.ID {
				in.Key = string(c.Key)
			}
		}
		if in.Key == "" && !p.Local && p.ID != "custom" {
			return p, bad("请先填写 %s 的密钥", p.Name)
		}
		return p, nil
	}
	api("GET /api/ai/providers", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return llm.Providers(), nil })
	api("POST /api/ai/detect", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in input
		if err := read(r, &in); err != nil {
			return nil, err
		}
		l := llm.Detect(in.Key)
		if l == nil {
			l = []llm.Provider{}
		}
		return map[string]any{"providers": l, "sure": len(l) == 1}, nil
	})
	api("POST /api/ai/models", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in input
		if err := read(r, &in); err != nil {
			return nil, err
		}
		p, err := resolve(&in)
		if err != nil {
			return nil, err
		}
		l, err := llm.List(r.Context(), p, in.Base, in.Key)
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		return map[string]any{"models": l}, nil
	})
	api("POST /api/ai/use", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in input
		if err := read(r, &in); err != nil {
			return nil, err
		}
		p, err := resolve(&in)
		if err != nil {
			return nil, err
		}
		if in.Model == "" {
			return nil, bad("请选一个模型")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
		defer cancel()
		cl := llm.Client{Kind: p.Kind, BaseURL: in.Base, Key: in.Key, Model: in.Model}
		if err := cl.Ping(ctx); err != nil {
			return nil, bad("%s", err.Error())
		}
		err = s.cfg.Update(func(c *config.Config) {
			c.LLM.Provider, c.LLM.Kind, c.LLM.BaseURL, c.LLM.Key, c.LLM.Model, c.LLM.Vision = p.ID, p.Kind, in.Base, config.Secret(in.Key), in.Model, in.Vision
		})
		if err != nil {
			return nil, err
		}
		s.eng.Log("info", "", "AI 改用 %s 的 %s", p.Name, in.Model)
		return done, nil
	})
	api("POST /api/ai/off", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		return done, s.cfg.Update(func(c *config.Config) { c.LLM = config.Config{}.LLM })
	})
}

// subRoutes 是查看、对比和选择字幕来源的接口。
func (s *Server) subRoutes(api register) {
	api("POST /api/subs/{act}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			ID, Key string
			N       *float64
			Keys    []string
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		n := -1.0
		if in.N != nil {
			n = *in.N
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		var out any = done
		var err error
		switch r.PathValue("act") {
		case "scan":
			s.eng.ScanNow(in.ID)
		case "pick":
			err = s.eng.PickSub(in.ID, n, in.Key)
		case "compare":
			out, err = s.eng.CompareSubs(ctx, in.ID, n, in.Keys)
		case "judge":
			out, err = s.eng.JudgeSubs(ctx, in.ID, n, in.Keys)
		default:
			return nil, apiError{404, "没有这个操作"}
		}
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		return out, nil
	})
}

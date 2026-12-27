package web

import (
	"cmp"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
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
		ID                         string // 要改的是哪一个，空的是新加一个
		Provider, Key, Base, Model string
		Account                    string // 用 ChatGPT 账号登录时是哪一个
		Vision                     bool
	}
	// 没有重新填密钥时，只有服务商和地址都没变才沿用保存过的，免得把密钥发给别的服务。
	resolve := func(in *input) (llm.Provider, error) {
		in.Key, in.Base = strings.TrimSpace(in.Key), strings.TrimSpace(in.Base)
		p, ok := llm.Find(in.Provider)
		if p.Kind == llm.ChatGPT.Kind {
			in.Key, in.Base = "", ""
			if !slices.ContainsFunc(s.cfg.Get().Accounts, func(a config.Account) bool { return a.Client == in.Account && in.Account != "" }) {
				return p, bad("请先登录 ChatGPT 账号")
			}
			return p, nil
		}
		in.Account = ""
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
		l := s.cfg.Get().AIs
		slices.SortStableFunc(l, func(a, b config.AI) int { // 同一家有好几个时先看正在改的那个
			return cmp.Compare(b2i(b.ID == in.ID), b2i(a.ID == in.ID))
		})
		for _, c := range l {
			was, _ := llm.ByBase(c.Kind, c.BaseURL)
			if in.Key == "" && (c.Provider == p.ID && (c.BaseURL == in.Base || c.BaseURL == "") || c.Provider == "" && was.ID == p.ID) {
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
		var l []llm.Model
		if in.Account != "" {
			l, err = s.eng.GPT.Client(in.Account, "").PlanModels(r.Context())
		} else {
			l, err = llm.List(r.Context(), p, in.Base, in.Key)
		}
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
		ai := config.AI{ID: in.ID, Provider: p.ID, Kind: p.Kind, BaseURL: in.Base, Key: config.Secret(in.Key), Model: in.Model, Vision: in.Vision, Account: in.Account}
		twin := func(l []config.AI) bool {
			return slices.ContainsFunc(l, func(x config.AI) bool {
				id, _ := llm.Label(x.Provider, x.Kind, x.BaseURL)
				return x.ID != ai.ID && id == ai.Provider && x.BaseURL == ai.BaseURL && x.Model == ai.Model && x.Key == ai.Key && x.Account == ai.Account
			})
		}
		if twin(s.cfg.Get().AIs) {
			return nil, bad("%s 的 %s 已经在列表里了", p.Name, in.Model)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
		defer cancel()
		cl := llm.Client{Kind: p.Kind, BaseURL: in.Base, Key: in.Key, Model: in.Model}
		if in.Account != "" {
			cl = s.eng.GPT.Client(in.Account, in.Model)
		}
		if err := cl.Ping(ctx); err != nil {
			return nil, bad("%s", err.Error())
		}
		added, was := false, ""
		err = s.cfg.Edit(func(c *config.Config) error {
			if twin(c.AIs) {
				return bad("%s 的 %s 已经在列表里了", p.Name, in.Model)
			}
			if i := slices.IndexFunc(c.AIs, func(x config.AI) bool { return ai.ID != "" && x.ID == ai.ID }); i >= 0 {
				was, c.AIs[i] = c.AIs[i].Account, ai
				return nil
			}
			ai.ID, added = rand.Text()[:10], true
			c.AIs = append(c.AIs, ai)
			return nil
		})
		if err != nil {
			return nil, err
		}
		s.eng.AI.Set(llm.Client{ID: ai.ID}, nil)
		go s.release(was)
		if added {
			s.eng.Log("info", "", "已接入 %s 的 %s", p.Name, in.Model)
		} else {
			s.eng.Log("info", "", "AI 改用 %s 的 %s", p.Name, in.Model)
		}
		return done, nil
	})
	api("POST /api/ai/order", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ IDs []string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		at := func(a config.AI) int { // 没提到的留在最后
			if i := slices.Index(in.IDs, a.ID); i >= 0 {
				return i
			}
			return len(in.IDs)
		}
		err := s.cfg.Update(func(c *config.Config) {
			slices.SortStableFunc(c.AIs, func(a, b config.AI) int { return cmp.Compare(at(a), at(b)) })
		})
		s.eng.AI.Changed()
		return done, err
	})
	api("POST /api/ai/remove", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ ID string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		was := ""
		err := s.cfg.Update(func(c *config.Config) {
			c.AIs = slices.DeleteFunc(c.AIs, func(a config.AI) bool {
				if a.ID == in.ID {
					was = a.Account
				}
				return a.ID == in.ID
			})
		})
		s.eng.AI.Changed()
		return map[string]bool{"ok": true, "told": s.release(was)}, err
	})
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

type aiRow struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Base     string `json:"base"`
	Model    string `json:"model"`
	Vision   bool   `json:"vision"`
	Local    bool   `json:"local"`             // 在主端本机运行，不用密钥
	Account  string `json:"account,omitempty"` // 用 ChatGPT 账号登录的
	Email    string `json:"email,omitempty"`
	Login    bool   `json:"login,omitempty"` // 要重新登录
	Now      bool   `json:"now"`             // 现在先用它
	Text     string `json:"text"`            // 近况
	Bad      bool   `json:"bad"`
}

// ais 按顺序列出接入的 AI 和近况，不含密钥。
func (s *Server) ais() []aiRow {
	out, now := []aiRow{}, false
	c := s.cfg.Get()
	for _, a := range c.AIs {
		r := aiRow{ID: a.ID, Base: a.BaseURL, Model: a.Model, Vision: a.Vision, Account: a.Account}
		if i := slices.IndexFunc(c.Accounts, func(x config.Account) bool { return x.Client == a.Account }); a.Account != "" {
			r.Login = i < 0 || !c.Accounts[i].Plan || c.Accounts[i].Refresh == ""
			if i >= 0 {
				r.Email = c.Accounts[i].Email
			}
		}
		r.Provider, r.Name = llm.Label(a.Provider, a.Kind, a.BaseURL)
		p, _ := llm.Find(r.Provider)
		r.Local = p.Local
		at := func(t time.Time) string { return t.Local().Format("15:04") }
		switch h := s.eng.AI.Get(a.ID); {
		case r.Login:
			r.Bad, r.Text = true, "要重新登录 ChatGPT 才能用"
		case s.eng.AI.Resting(a.ID):
			r.Bad, r.Text = true, h.Err+"，"+at(h.Until)+" 再试"
		case h.Err != "":
			r.Text = "刚才" + h.Err + "，下次再试"
		case !h.OK.IsZero():
			r.Text = "正常，" + at(h.OK) + " 用过"
		}
		if !now && !r.Bad {
			r.Now, now = true, true
		}
		out = append(out, r)
	}
	return out
}

// testAIs 把每个 AI 都测一遍，并按结果更新近况。
func (s *Server) testAIs(ctx context.Context) any {
	l := s.eng.LLM().List
	errs := make([]string, len(l))
	var wg sync.WaitGroup
	for i, c := range l {
		wg.Go(func() {
			err := c.Ping(ctx)
			s.eng.AI.Set(c, err)
			if err != nil {
				errs[i] = c.Name + "：" + err.Error()
			}
		})
	}
	wg.Wait()
	return map[string]any{"count": len(l), "bad": slices.DeleteFunc(errs, func(s string) bool { return s == "" })}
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

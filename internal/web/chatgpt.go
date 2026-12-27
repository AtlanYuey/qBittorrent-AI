package web

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/chatgpt"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
)

type accountRow struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	In    bool   `json:"in"` // 还登录着，可以直接选模型
}

// accounts 列出登录过的 ChatGPT 账号，不含令牌。
func (s *Server) accounts() []accountRow {
	out := []accountRow{}
	for _, a := range s.cfg.Get().Accounts {
		out = append(out, accountRow{a.Client, a.Email, a.Plan && a.Refresh != ""})
	}
	return out
}

// chatgptRoutes 是用 ChatGPT 账号登录的接口。
//
// 登录在浏览器里进行，完成后浏览器会打开本机的 127.0.0.1。浏览器就在主端上时由 /auth/callback 接住；
// 在连接端上时由那边的程序接住再转交；用手机等设备登录时，把打不开的那个网址粘贴过来。
func (s *Server) chatgptRoutes(mux *http.ServeMux, api register) {
	gpt := s.eng.GPT
	mux.HandleFunc("GET "+chatgpt.Callback, func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r) || !localHost(r) {
			http.NotFound(w, r)
			return
		}
		_, err := s.signIn(r.Context(), r.URL.Query())
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		_, _ = io.WriteString(w, signedPage(err))
	})
	api("POST /api/ai/chatgpt/{act}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			Account, Login, URL string
			Port                int // 连接端自己等着接收结果的端口，0 表示由主端接收
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		fail := func(err error) error { return bad("%s", err.Error()) }
		switch r.PathValue("act") {
		case "start":
			if in.Port == 0 {
				s.mu.Lock()
				in.Port = s.port
				s.mu.Unlock()
			}
			if in.Port < 1 || in.Port > 65535 {
				return nil, bad("端口不对")
			}
			id, link, err := gpt.Start(in.Account, in.Port)
			if err != nil {
				return nil, fail(err)
			}
			return map[string]string{"login": id, "url": link}, nil
		case "wait": // 最多等两分钟，没完成就让界面再问一次
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
			defer cancel()
			res, err := gpt.Wait(ctx, in.Login)
			if errors.Is(err, chatgpt.ErrWaiting) {
				return map[string]bool{"wait": true}, nil
			}
			if err != nil {
				return nil, fail(err)
			}
			return res, nil
		case "finish":
			_, q, _ := strings.Cut(strings.TrimSpace(in.URL), "?")
			q, _, _ = strings.Cut(q, "#")
			v, err := url.ParseQuery(q)
			if err != nil || v.Get("state") == "" {
				return nil, bad("这不是登录后的网址。它以 http://127.0.0.1 开头，请完整复制")
			}
			res, err := s.signIn(r.Context(), v)
			if err != nil {
				return nil, fail(err)
			}
			return res, nil
		case "forget":
			if slices.ContainsFunc(s.cfg.Get().AIs, func(a config.AI) bool { return a.Account == in.Account }) {
				return nil, bad("这个账号还在用，请先删除用它的 AI")
			}
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			told, err := gpt.Forget(ctx, in.Account)
			if err != nil {
				return nil, fail(err)
			}
			return map[string]bool{"told": told}, nil
		}
		return nil, apiError{404, "没有这个操作"}
	})
}

// signIn 完成一次登录；重新登录的账号，用它的 AI 马上恢复使用。
func (s *Server) signIn(ctx context.Context, q url.Values) (chatgpt.Result, error) {
	res, err := s.eng.GPT.Finish(ctx, q)
	if err != nil {
		return res, err
	}
	s.eng.Log("info", "", "已登录 ChatGPT 账号")
	for _, a := range s.cfg.Get().AIs {
		if a.Account == res.Account {
			s.eng.AI.Clear(a.ID)
		}
	}
	return res, nil
}

// release 在一个 ChatGPT 账号不再被任何 AI 用到时退出登录，之后还能从列表里重新登录。
func (s *Server) release(account string) (told bool) {
	if account == "" || slices.ContainsFunc(s.cfg.Get().AIs, func(a config.AI) bool { return a.Account == account }) {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	told, _ = s.eng.GPT.Logout(ctx, account)
	return told
}

func signedPage(err error) string {
	title, text := "登录完成", "可以关掉这个页面，回到 AY-Anime 选模型了。"
	if err != nil {
		title, text = "没有登录成功", err.Error()
	}
	return `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>AY-Anime</title>
<style>:root{color-scheme:light dark}body{font:16px/1.7 "Segoe UI","Microsoft YaHei",sans-serif;display:grid;place-content:center;min-height:90vh;margin:0 24px;text-align:center}h1{font-size:22px;margin:0 0 6px}p{margin:0;opacity:.75;max-width:32em}</style>
<h1>` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(text) + `</p></html>`
}

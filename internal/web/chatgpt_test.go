package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AtlanYuey/qBittorrent-AI/internal/chatgpt/fakegpt"
)

// 用 ChatGPT 账号登录：浏览器在主端、连接端、手机上三种情况，以及令牌不外泄。
func TestChatGPT(t *testing.T) {
	s, do := setup(t)
	f := fakegpt.New()
	defer f.Close()
	s.eng.GPT.Issuer, s.eng.GPT.API = f.URL, f.URL+"/v1"
	post := func(path string, v map[string]any) (int, map[string]any) {
		b, _ := json.Marshal(v)
		r := do(call{method: "POST", path: path, body: string(b), from: local, host: lhost})
		return r.StatusCode, body(t, r)
	}
	must := func(path string, v map[string]any) map[string]any {
		t.Helper()
		c, m := post(path, v)
		if c != 200 {
			t.Fatal(path, m)
		}
		return m
	}
	browse := func(link any) *url.URL {
		c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := c.Get(link.(string))
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		u, err := r.Location()
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	if c, m := post("/api/ai/models", map[string]any{"Provider": "chatgpt", "Account": "x"}); c != 400 || !strings.Contains(m["error"].(string), "先登录") {
		t.Error(m)
	}
	// 浏览器就在主端上：主端自己接住结果。
	s.port = 8686
	st := must("/api/ai/chatgpt/start", map[string]any{})
	back := browse(st["url"])
	if back.Host != lhost {
		t.Fatal(back)
	}
	get := func(from, host string) (int, string) {
		r := do(call{method: "GET", path: back.RequestURI(), from: from, host: host, noHeader: true})
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if c, _ := get(lan, lanURL); c != 404 {
		t.Error("别的电脑也能交登录结果", c)
	}
	if c, _ := get(local, "evil.example"); c != 404 {
		t.Error("域名重绑定没有挡住", c)
	}
	if c, p := get(local, lhost); c != 200 || !strings.Contains(p, "登录完成") {
		t.Fatal(c, p)
	}
	if _, p := get(local, lhost); !strings.Contains(p, "没有登录成功") {
		t.Error("同一个结果用了两次")
	}
	res := must("/api/ai/chatgpt/wait", map[string]any{"Login": st["login"]})
	acc := res["account"].(string)
	if res["first"] != true || res["email"] != "demo@example.com" {
		t.Fatal(res)
	}
	m := must("/api/ai/models", map[string]any{"Provider": "chatgpt", "Account": acc})
	if l := m["models"].([]any); len(l) != 3 {
		t.Fatal(l)
	}
	use := map[string]any{"Provider": "chatgpt", "Account": acc, "Model": "gpt-6.2-sol", "Vision": true}
	must("/api/ai/use", use)
	if c, _ := post("/api/ai/use", use); c != 400 {
		t.Error("同一个模型加了两次")
	}
	row := s.ais()[0]
	if row.Name != "ChatGPT" || row.Email != "demo@example.com" || row.Login || !row.Now {
		t.Fatalf("%+v", row)
	}
	if m := must("/api/test/ai", map[string]any{}); m["count"] != 1.0 || len(m["bad"].([]any)) != 0 {
		t.Fatal(m)
	}
	// 令牌不能从任何接口看到；普通的设置接口也改不了账号。
	host := s.cfg.Get().AIHost
	for _, p := range []string{"/api/state", "/api/config"} {
		b, _ := io.ReadAll(do(call{method: "GET", path: p, from: local, host: lhost}).Body)
		if x := string(b); strings.Contains(x, "access-") || strings.Contains(x, "refresh-") || strings.Contains(x, host) {
			t.Error(p, "带出了令牌")
		}
	}
	must("/api/config", map[string]any{"Config": map[string]any{"accounts": []any{}, "aiHost": "x", "ais": []any{}, "root": t.TempDir()}})
	if c := s.cfg.Get(); len(c.Accounts) != 1 || c.AIHost != host || len(c.AIs) != 1 {
		t.Fatal("设置接口改掉了账号")
	}
	b, _ := os.ReadFile(filepath.Join(s.dir, "config.json"))
	if strings.Contains(string(b), `"refresh-`) {
		t.Error("令牌没有经过加密字段存盘")
	}
	// 连接端：结果由那边的程序接住后转交，端口是它自己的。
	st = must("/api/ai/chatgpt/start", map[string]any{"Account": acc, "Port": 54321})
	if back = browse(st["url"]); back.Host != "127.0.0.1:54321" {
		t.Fatal(back)
	}
	if m := must("/api/ai/chatgpt/finish", map[string]any{"URL": back.RequestURI()}); m["first"] != false {
		t.Fatal(m)
	}
	// 手机：粘贴整个网址；贴错了要说明白。
	if c, m := post("/api/ai/chatgpt/finish", map[string]any{"URL": "https://chatgpt.com/"}); c != 400 || !strings.Contains(m["error"].(string), "127.0.0.1") {
		t.Error(m)
	}
	f.Email = "second@example.com"
	st = must("/api/ai/chatgpt/start", map[string]any{})
	second := must("/api/ai/chatgpt/finish", map[string]any{"URL": " " + browse(st["url"]).String() + "\n"})["account"].(string)
	if l := s.accounts(); len(l) != 2 || !l[1].In {
		t.Fatal(l)
	}
	if c, _ := post("/api/ai/chatgpt/forget", map[string]any{"Account": acc}); c != 400 {
		t.Error("还在用的账号被移除了")
	}
	must("/api/ai/chatgpt/forget", map[string]any{"Account": second})
	// 删掉最后一个用它的 AI 就退出登录，但记得这个账号，重新登录后能接着用。
	if m := must("/api/ai/remove", map[string]any{"ID": row.ID}); m["told"] != true || len(f.Revoked) != 2 {
		t.Fatal(m, f.Revoked)
	}
	if l := s.accounts(); len(l) != 1 || l[0].In || l[0].ID != acc {
		t.Fatal(l)
	}
	if c, m := post("/api/ai/models", map[string]any{"Provider": "chatgpt", "Account": acc}); c != 400 || !strings.Contains(m["error"].(string), "重新登录") {
		t.Error(m)
	}
	if r := do(call{method: "POST", path: "/api/ai/chatgpt/start", body: "{}", from: lan, host: lanURL}); r.StatusCode != 401 {
		t.Error("没登录的设备也能操作账号", r.StatusCode)
	}
}

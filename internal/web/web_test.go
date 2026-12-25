package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/engine"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
)

type call struct {
	method, path, body, from, host, cookie string
	noHeader                               bool
}

func setup(t *testing.T) (*Server, func(call) *http.Response) {
	dir := t.TempDir()
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := tg.New(dir)
	e, err := engine.New(dir, cfg, m)
	if err != nil {
		t.Fatal(err)
	}
	s := New(dir, cfg, e, m)
	h := s.Handler()
	return s, func(c call) *http.Response {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.RemoteAddr, r.Host = c.from+":5555", c.host
		if !c.noHeader {
			r.Header.Set("X-ZF", "1")
		}
		if c.cookie != "" {
			r.Header.Set("Cookie", c.cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
}

const (
	local  = "127.0.0.1"
	lan    = "192.168.1.20"
	lhost  = "127.0.0.1:8686"
	lanURL = "192.168.1.5:8686"
)

func TestAccess(t *testing.T) {
	s, do := setup(t)
	want := func(name string, c call, code int) *http.Response {
		t.Helper()
		r := do(c)
		if r.StatusCode != code {
			t.Errorf("%s：得到 %d，应为 %d", name, r.StatusCode, code)
		}
		return r
	}
	get := func(from, host, cookie string) call {
		return call{method: "GET", path: "/api/state", from: from, host: host, cookie: cookie}
	}
	want("没设密码时本机可用", get(local, lhost, ""), 200)
	want("没设密码时局域网不可用", get(lan, lanURL, ""), 401)
	want("域名重绑定", get(local, "evil.example:8686", ""), 401)
	want("局域网不能抢先设密码", call{method: "POST", path: "/api/password", body: `{"New":"hacker1"}`, from: lan, host: lanURL}, 401)
	want("跨站请求没有自定义头", call{method: "POST", path: "/api/password", body: `{"New":"hacker1"}`, from: local, host: lhost, noHeader: true}, 403)
	want("密码太短", call{method: "POST", path: "/api/password", body: `{"New":"123"}`, from: local, host: lhost}, 400)
	want("本机设密码", call{method: "POST", path: "/api/password", body: `{"New":"secret-1"}`, from: local, host: lhost}, 200)
	want("设密码后本机也要登录", get(local, lhost, ""), 401)

	r := want("局域网登录", call{method: "POST", path: "/api/login", body: `{"Password":"secret-1"}`, from: lan, host: lanURL}, 200)
	ck := r.Header.Get("Set-Cookie")
	if !strings.Contains(ck, "HttpOnly") || !strings.Contains(ck, "SameSite=Strict") {
		t.Error("cookie 属性不对：", ck)
	}
	cookie, _, _ := strings.Cut(ck, ";")
	want("登录后可用", get(lan, lanURL, cookie), 200)
	want("局域网改密码要旧密码", call{method: "POST", path: "/api/password", body: `{"Old":"x","New":"secret-2"}`, from: lan, host: lanURL, cookie: cookie}, 403)

	// 本机窗口的一次性令牌只能用一次，而且只认本机。
	tok := s.auth.oneTime()
	if r := do(call{method: "GET", path: "/?t=" + tok, from: lan, host: lanURL}); r.Header.Get("Set-Cookie") != "" {
		t.Error("局域网不能使用本机令牌")
	}
	r = do(call{method: "GET", path: "/?t=" + tok, from: local, host: lhost})
	c2, _, _ := strings.Cut(r.Header.Get("Set-Cookie"), ";")
	want("本机令牌", get(local, lhost, c2), 200)
	if r := do(call{method: "GET", path: "/?t=" + tok, from: local, host: lhost}); r.Header.Get("Set-Cookie") != "" {
		t.Error("令牌被重复使用")
	}
	want("本机忘记密码可重设", call{method: "POST", path: "/api/password", body: `{"New":"secret-3"}`, from: local, host: lhost, cookie: c2}, 200)
	want("改密码后旧登录失效", get(lan, lanURL, cookie), 401)

	for i := 0; i < 5; i++ {
		do(call{method: "POST", path: "/api/login", body: `{"Password":"bad"}`, from: lan, host: lanURL})
	}
	want("连续输错后锁定", call{method: "POST", path: "/api/login", body: `{"Password":"secret-3"}`, from: lan, host: lanURL}, 403)
	want("不影响其他设备", call{method: "POST", path: "/api/login", body: `{"Password":"secret-3"}`, from: "192.168.1.30", host: lanURL}, 200)
}

func TestConfigSecrets(t *testing.T) {
	s, do := setup(t)
	root := t.TempDir()
	body, _ := json.Marshal(map[string]any{"config": map[string]any{"root": root, "qb": map[string]string{"url": "http://127.0.0.1:1", "user": "admin", "pass": "QBSECRET"},
		"llm": map[string]string{"kind": "openai", "baseUrl": "https://api.example.com/v1", "key": "LLMSECRET", "model": "m"}, "tg": map[string]any{"apiId": 0, "apiHash": "TGSECRET"}}})
	if r := do(call{method: "POST", path: "/api/config", body: string(body), from: local, host: lhost}); r.StatusCode != 200 {
		t.Fatal(r.Status)
	}
	r := do(call{method: "GET", path: "/api/config", from: local, host: lhost})
	var sb strings.Builder
	b := make([]byte, 1<<20)
	n, _ := r.Body.Read(b)
	sb.Write(b[:n])
	if strings.Contains(sb.String(), "SECRET") || !strings.Contains(sb.String(), `"qbPass":true`) {
		t.Error("设置接口泄露了密码：", sb.String())
	}
	// 留空不改；换了 AI 地址必须重新填密钥。
	keep := `{"config":{"qb":{"url":"http://127.0.0.1:2","user":"admin","pass":""}}}`
	if r := do(call{method: "POST", path: "/api/config", body: keep, from: local, host: lhost}); r.StatusCode != 200 {
		t.Error(r.Status)
	}
	if c := s.cfg.Get(); c.QB.Pass != "QBSECRET" || c.QB.URL != "http://127.0.0.1:2" || c.Root != root {
		t.Error("留空时应保留原密码和其他设置")
	}
	if r := do(call{method: "POST", path: "/api/test/ai", body: `{"config":{"llm":{"kind":"openai","baseUrl":"https://evil.example/v1","model":"m"}}}`, from: local, host: lhost}); r.StatusCode != 400 {
		t.Error("不应把旧密钥发往新地址：", r.Status)
	}
	if r := do(call{method: "GET", path: "/api/image?u=http://127.0.0.1:1/x", from: local, host: lhost}); r.StatusCode != 400 {
		t.Error("图片接口只能访问 Bangumi")
	}
}

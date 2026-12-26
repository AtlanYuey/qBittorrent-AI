package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/engine"
	"github.com/AtlanYuey/qBittorrent-AI/internal/llm"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
)

type call struct {
	method, path, body, from, host, cookie, token string
	noHeader                                      bool
}

func setup(t *testing.T) (*Server, func(call) *http.Response) {
	dir := t.TempDir()
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Get()
	c.Web = true
	if err := cfg.Set(c); err != nil {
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
		if c.token != "" {
			r.Header.Set("Authorization", "Bearer "+c.token)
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
		"ais": []any{map[string]string{"id": "1", "kind": "openai", "baseUrl": "https://api.example.com/v1", "key": "LLMSECRET", "model": "m"}}, "tg": map[string]any{"apiId": 0, "apiHash": "TGSECRET"}}})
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
	// 留空不改。
	keep := `{"config":{"qb":{"url":"http://127.0.0.1:2","user":"admin","pass":""}}}`
	if r := do(call{method: "POST", path: "/api/config", body: keep, from: local, host: lhost}); r.StatusCode != 200 {
		t.Error(r.Status)
	}
	if c := s.cfg.Get(); c.QB.Pass != "QBSECRET" || c.QB.URL != "http://127.0.0.1:2" || c.Root != root {
		t.Error("留空时应保留原密码和其他设置")
	}
	if len(s.cfg.Get().AIs) > 0 {
		t.Error("普通设置接口不应能改 AI 密钥和地址")
	}
	if r := do(call{method: "GET", path: "/api/image?u=http://127.0.0.1:1/x", from: local, host: lhost}); r.StatusCode != 400 {
		t.Error("图片接口只能访问 Bangumi")
	}
}

// 几项设置同时存，一项都不能丢。
func TestConfigTogether(t *testing.T) {
	s, do := setup(t)
	var wg sync.WaitGroup
	for _, b := range []string{`{"rippers":["A","B"]}`, `{"rippersNew":["C"]}`, `{"waitHours":9}`, `{"dayEnd":26}`, `{"groups":["D"]}`, `{"seedDays":3}`} {
		wg.Go(func() {
			if r := do(call{method: "POST", path: "/api/config", body: `{"config":` + b + `}`, from: local, host: lhost}); r.StatusCode != 200 {
				t.Error(b, r.Status)
			}
		})
	}
	wg.Wait()
	c := s.cfg.Get()
	if len(c.Rippers) != 2 || len(c.RippersNew) != 1 || c.WaitHours != 9 || c.DayEnd != 26 || len(c.Groups) != 1 || c.SeedDays != 3 {
		t.Errorf("有设置丢了：%+v", c)
	}
}

func body(t *testing.T, r *http.Response) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPair(t *testing.T) {
	s, do := setup(t)
	c := s.cfg.Get()
	c.Web = false
	_ = s.cfg.Set(c)
	state := func(from, tok string) int {
		return do(call{method: "GET", path: "/api/state", from: from, host: lanURL, token: tok}).StatusCode
	}
	if r := do(call{method: "GET", path: "/", from: local, host: lhost}); r.StatusCode != 403 {
		t.Error("没打开浏览器访问时，网页应该打不开：", r.StatusCode)
	}
	if do(call{method: "GET", path: "/api/state", from: local, host: lhost}).StatusCode != 401 {
		t.Error("没打开浏览器访问时，本机网页也不能用接口")
	}
	if state(local, s.local) != 200 || state(lan, s.local) != 401 || state(local, "x") != 401 {
		t.Error("本机密钥的检查不对")
	}
	pair := func(code, from string) *http.Response {
		return do(call{method: "POST", path: "/api/pair", body: `{"Code":"` + code + `","Name":"书房电脑"}`, from: from, host: lanURL})
	}
	if pair("123456", lan).StatusCode != 403 {
		t.Error("还没生成配对码就配对成功了")
	}
	if do(call{method: "POST", path: "/api/pair/new", from: lan, host: lanURL}).StatusCode != 401 {
		t.Error("没有授权也能生成配对码")
	}
	code := body(t, do(call{method: "POST", path: "/api/pair/new", from: local, host: lhost, token: s.local}))["code"].(string)
	if pair(code, "8.8.8.8").StatusCode != 403 {
		t.Error("外网地址也能配对")
	}
	if pair(code[:3]+" "+code[3:], lan).StatusCode != 200 {
		t.Fatal("配对失败")
	}
	if pair(code, lan).StatusCode != 403 {
		t.Error("配对码用了两次")
	}
	code = body(t, do(call{method: "POST", path: "/api/pair/new", from: local, host: lhost, token: s.local}))["code"].(string)
	wrong := "000000"
	if wrong == code {
		wrong = "000001"
	}
	for range 5 {
		pair(wrong, lan)
	}
	if pair(code, lan).StatusCode != 403 {
		t.Error("猜错 5 次后配对码还有效")
	}
	code, _ = s.dev.newCode()
	tok := body(t, pair(code, lan))["token"].(string)
	if state(lan, tok) != 200 {
		t.Fatal("配对后不能用")
	}
	if len(newDevices(s.dir).List) != 2 {
		t.Error("设备没有保存")
	}
	var list []map[string]any
	_ = json.NewDecoder(do(call{method: "GET", path: "/api/devices", from: lan, host: lanURL, token: tok}).Body).Decode(&list)
	id := ""
	for _, d := range list {
		if d["hash"] != nil {
			t.Error("接口泄露了令牌哈希")
		}
		if d["me"] == true {
			id = d["id"].(string)
		}
	}
	do(call{method: "POST", path: "/api/devices/remove", body: `{"ID":"` + id + `"}`, from: local, host: lhost, token: s.local})
	if state(lan, tok) != 401 {
		t.Error("移除设备后仍然能用")
	}
	// 设了访问密码时，也可以直接用密码连接。
	if do(call{method: "POST", path: "/api/password", body: `{"New":"secret-1"}`, from: local, host: lhost, token: s.local}).StatusCode != 200 {
		t.Fatal("设置密码失败")
	}
	if pair("bad-pass", lan).StatusCode != 403 || pair("secret-1", lan).StatusCode != 200 {
		t.Error("用密码连接不对")
	}
}

func TestDiscoverAndLocal(t *testing.T) {
	s, _ := setup(t)
	p, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.UDPPort = p.LocalAddr().(*net.UDPAddr).Port
	p.Close()
	c := s.cfg.Get()
	c.Port = 18686
	_ = s.cfg.Set(c)
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	conn, _ := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", s.UDPPort))
	_, _ = conn.Write([]byte("别的程序"))
	_, _ = conn.Write([]byte(discoverAsk))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	b := make([]byte, 500)
	n, err := conn.Read(b)
	var m map[string]any
	if err != nil || json.Unmarshal(b[:n], &m) != nil || m["id"] != s.dev.Host || m["port"].(float64) != float64(s.port) {
		t.Fatalf("%v %s", err, b[:n])
	}
	var core struct {
		Port int
		Key  string
	}
	raw, _ := os.ReadFile(filepath.Join(s.dir, "core.json"))
	_ = json.Unmarshal(raw, &core)
	// 只有带着本机密钥才能让后台程序退出。
	gone := make(chan bool, 1)
	s.Exit = func() { gone <- true }
	for _, x := range []struct {
		key  string
		code int
	}{{"", 403}, {"wrong", 401}, {core.Key, 200}} {
		q, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/exit", core.Port), nil)
		q.Header.Set("X-ZF", "1")
		if x.key != "" {
			q.Header.Set("Authorization", "Bearer "+x.key)
		}
		if resp, err := http.DefaultClient.Do(q); err != nil || resp.StatusCode != x.code {
			t.Fatal(x, err, resp)
		}
	}
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Fatal("没有退出")
	}
	r, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/stream?chat=1", core.Port), nil)
	r.Header.Set("Authorization", "Bearer "+core.Key)
	resp, err := http.DefaultClient.Do(r)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(err, resp)
	}
	defer resp.Body.Close()
	got := ""
	sc := bufio.NewScanner(resp.Body)
	next := func(want string) {
		t.Helper()
		for sc.Scan() {
			if got = sc.Text(); strings.Contains(got, want) {
				return
			}
		}
		t.Fatal("没有收到 ", want)
	}
	next("event: chat")
	if _, err := s.eng.Chat.Send("你好", nil); err != nil {
		t.Fatal(err)
	}
	next("你好")
	s.eng.Log("info", "", "测试")
	next("change")
}

func TestAISetup(t *testing.T) {
	s, do := setup(t)
	var keys []string
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer good" {
			http.Error(w, `{"error":{"message":"bad key"}}`, 401)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"text-embedding-3"},{"id":"chat-mini"},{"id":"chat-vl-max"},{"id":"tts-1"}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"},"finish_reason":"stop"}]}`))
	}))
	defer ai.Close()
	post := func(path string, v map[string]any) *http.Response {
		b, _ := json.Marshal(v)
		return do(call{method: "POST", path: path, body: string(b), from: local, host: lhost})
	}
	r := post("/api/ai/models", map[string]any{"Provider": "custom", "Base": ai.URL + "/v1", "Key": "bad"})
	if m := body(t, r); r.StatusCode != 400 || !strings.Contains(m["error"].(string), "密钥不对") {
		t.Error(m)
	}
	m := body(t, post("/api/ai/models", map[string]any{"Provider": "custom", "Base": ai.URL + "/v1", "Key": "good"}))
	l := m["models"].([]any)
	if len(l) != 2 || l[0].(map[string]any)["id"] != "chat-vl-max" || l[0].(map[string]any)["vision"] != true || l[1].(map[string]any)["vision"] != false {
		t.Fatal(m)
	}
	if r := post("/api/ai/use", map[string]any{"Provider": "custom", "Base": ai.URL + "/v1", "Key": "good", "Model": "chat-vl-max", "Vision": true}); r.StatusCode != 200 {
		t.Fatal(body(t, r))
	}
	have := func(want ...string) {
		t.Helper()
		var got []string
		for _, c := range s.cfg.Get().AIs {
			got = append(got, c.Model)
			if c.Key != "good" || c.Provider != "custom" || c.ID == "" {
				t.Error(c)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("得到 %v，应为 %v", got, want)
		}
	}
	have("chat-vl-max")
	first := s.cfg.Get().AIs[0].ID
	// 不重填密钥也能再加一个模型、换模型；换了地址或服务商就不能沿用旧密钥。
	if r := post("/api/ai/use", map[string]any{"Provider": "custom", "Base": ai.URL + "/v1", "Model": "chat-mini"}); r.StatusCode != 200 {
		t.Error(body(t, r))
	}
	have("chat-vl-max", "chat-mini")
	if r := post("/api/ai/use", map[string]any{"Provider": "custom", "Base": ai.URL + "/v1", "Model": "chat-mini"}); r.StatusCode != 400 {
		t.Error("同一个模型不应加两次")
	}
	if r := post("/api/ai/use", map[string]any{"ID": first, "Provider": "custom", "Base": ai.URL + "/v1", "Model": "chat-pro"}); r.StatusCode != 200 {
		t.Error(body(t, r))
	}
	have("chat-pro", "chat-mini")
	post("/api/ai/order", map[string]any{"IDs": []string{s.cfg.Get().AIs[1].ID, first}})
	have("chat-mini", "chat-pro")
	// 普通设置接口存别的东西时，不影响 AI。
	post("/api/config", map[string]any{"config": map[string]any{"aiWait": 30, "ais": []any{map[string]any{"id": first, "key": "x"}}}})
	have("chat-mini", "chat-pro")
	for _, p := range []string{"/api/state", "/api/config"} {
		b, _ := io.ReadAll(do(call{method: "GET", path: p, from: local, host: lhost}).Body)
		if strings.Contains(string(b), `"good"`) || strings.Contains(string(b), "chat-pro") != (p == "/api/state") {
			t.Error(p, string(b))
		}
	}
	if m := body(t, post("/api/test/ai", map[string]any{})); m["count"] != 2.0 || len(m["bad"].([]any)) != 0 {
		t.Error(m)
	}
	keys = nil
	post("/api/ai/models", map[string]any{"Provider": "custom", "Base": ai.URL + "/v2"})
	if len(keys) != 1 || strings.Contains(keys[0], "good") {
		t.Error("旧密钥发给了新地址：", keys)
	}
	if r := post("/api/ai/models", map[string]any{"Provider": "deepseek"}); r.StatusCode != 400 {
		t.Error("换服务商后应要求重新填密钥：", r.StatusCode)
	}
	post("/api/ai/remove", map[string]any{"ID": first})
	have("chat-mini")
	d := body(t, post("/api/ai/detect", map[string]any{"Key": "sk-ant-api03-xxxx"}))
	if d["sure"] != true || d["providers"].([]any)[0].(map[string]any)["id"] != "anthropic" {
		t.Error(d)
	}
	if d := body(t, post("/api/ai/detect", map[string]any{"Key": "sk-" + strings.Repeat("0a", 16)})); d["sure"] != false || len(d["providers"].([]any)) < 2 {
		t.Error("多家共用的格式不能自作主张：", d)
	}
	if n := len(llm.Providers()); n < 250 {
		t.Error("服务商目录太少：", n)
	}
}

package chatgpt

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/chatgpt/fakegpt"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/llm"
)

func setup(t *testing.T) (*fakegpt.Server, *Manager, *config.Store) {
	f := fakegpt.New()
	t.Cleanup(f.Close)
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(cfg)
	m.Issuer, m.API = f.URL, f.URL+"/v1"
	return f, m, cfg
}

// visit 像浏览器那样打开登录网址，返回最后跳回本机时带的参数。
func visit(t *testing.T, link string) url.Values {
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	u, err := r.Location()
	if err != nil || !strings.HasPrefix(u.String(), "http://127.0.0.1:8686/auth/callback?") {
		t.Fatalf("跳转不对：%v %v", u, err)
	}
	return u.Query()
}

func login(t *testing.T, m *Manager, account string) (Result, error) {
	id, link, err := m.Start(account, 8686)
	if err != nil {
		t.Fatal(err)
	}
	res, err := m.Finish(t.Context(), visit(t, link))
	again, e2 := m.Wait(t.Context(), id)
	if res != again || err != e2 {
		t.Fatalf("界面等到的结果不一样：%v %v / %v %v", res, err, again, e2)
	}
	return res, err
}

func TestLogin(t *testing.T) {
	f, m, cfg := setup(t)
	res, err := login(t, m, "")
	if err != nil || res.Account != "oaiapp_demo" || res.Email != "demo@example.com" || !res.First {
		t.Fatalf("%+v %v", res, err)
	}
	q := f.Auth
	host := cfg.Get().AIHost
	if q.Get("client_id") != "dynamic_agent_client" || q.Get("agent_name_hint") != "AY-Anime" || q.Get("ext_agent_host_id") != host || !strings.HasPrefix(host, "urn:uuid:") || len(host) != 45 ||
		q.Get("resource") != "https://api.openai.com/v1" || !strings.Contains(q.Get("scope"), usePlan) || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("授权请求不对：%v", q)
	}
	// 重新登录同一个账号：沿用编号，不再登记。
	res, err = login(t, m, res.Account)
	if err != nil || res.First || f.Auth.Get("client_id") != "oaiapp_demo" || f.Auth.Has("agent_name_hint") || f.Auth.Get("ext_agent_host_id") != host || len(cfg.Get().Accounts) != 1 {
		t.Fatalf("%+v %v %v", res, err, f.Auth)
	}
	// 用别的账号去顶替会被拦下，原来的登录不受影响。
	f.Email = "other@example.com"
	keep := cfg.Get().Accounts[0]
	if _, err = login(t, m, res.Account); err == nil || cfg.Get().Accounts[0] != keep {
		t.Fatal("换了账号却没有拦下")
	}
	if r, err := login(t, m, ""); err != nil || !r.First || len(cfg.Get().Accounts) != 2 {
		t.Fatal(r, err)
	}
	if _, _, err := m.Start("没有这个", 1); err == nil {
		t.Fatal("不存在的账号也能登录")
	}
}

func TestLoginRefused(t *testing.T) {
	f, m, cfg := setup(t)
	_, link, _ := m.Start("", 8686)
	q := visit(t, link)
	forged := url.Values{"state": {"x"}, "code": {"c"}, "client_id": {"c"}}
	if _, err := m.Finish(t.Context(), forged); err == nil {
		t.Fatal("state 不对也接受了")
	}
	if _, err := m.Finish(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Finish(t.Context(), q); err == nil {
		t.Fatal("同一个结果用了两次")
	}
	_ = cfg.Update(func(c *config.Config) { c.Accounts = nil })
	f.BadSig = true
	if _, err := login(t, m, ""); err == nil || len(cfg.Get().Accounts) != 0 {
		t.Fatal("签名不对也接受了")
	}
	f.BadSig, f.Deny = false, true
	if _, err := login(t, m, ""); err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatal(err)
	}
	// 登录了但没同意用套餐：说清楚，下次重新征求同意。
	f.Deny, f.NoPlan = false, true
	if _, err := login(t, m, ""); err == nil || !strings.Contains(err.Error(), "没有允许") {
		t.Fatal(err)
	}
	if _, err := m.Token(t.Context(), "oaiapp_demo", ""); err == nil {
		t.Fatal("没同意也给了令牌")
	}
	f.NoPlan = false
	if _, err := login(t, m, "oaiapp_demo"); err != nil || f.Auth.Get("prompt") != "consent" {
		t.Fatal(err, f.Auth)
	}
	// 过期的登录。
	id, link, _ := m.Start("", 8686)
	q = visit(t, link)
	m.now = func() time.Time { return time.Now().Add(20 * time.Minute) }
	if _, err := m.Finish(t.Context(), q); err == nil {
		t.Fatal("过期了还能用")
	}
	if _, err := m.Wait(t.Context(), id); err == nil || errors.Is(err, ErrWaiting) {
		t.Fatal(err)
	}
}

func TestRenew(t *testing.T) {
	f, m, cfg := setup(t)
	if _, err := login(t, m, ""); err != nil {
		t.Fatal(err)
	}
	get := func(old string) (string, error) { return m.Token(t.Context(), "oaiapp_demo", old) }
	if s, _ := get(""); s != "access-1" {
		t.Fatal(s)
	}
	// 快到期时换新的；好几件事同时要用也只换一次，否则旧令牌重复使用会被作废。
	m.now = func() time.Time { return time.Now().Add(57 * time.Minute) }
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if s, err := get(""); s != "access-2" || err != nil {
				t.Error(s, err)
			}
		})
	}
	wg.Wait()
	if s, _ := get("access-1"); s != "access-2" { // 别处已经换过，不用再换
		t.Fatal(s)
	}
	if s, _ := get("access-2"); s != "access-3" {
		t.Fatal(s)
	}
	// 很久没用到也要定期换。
	m.now = func() time.Time { return time.Now().Add(9 * 24 * time.Hour) }
	m.keep(t.Context())
	if a := cfg.Get().Accounts[0]; a.Refresh != "refresh-4" {
		t.Fatal(a.Refresh)
	}
	// 网络不通时保留登录。
	url := m.Issuer
	m.Issuer = "http://127.0.0.1:1"
	var e *llm.Error
	m.now = func() time.Time { return time.Now().Add(20 * 24 * time.Hour) }
	if _, err := get(""); !errors.As(err, &e) || e.Kind != llm.Down || cfg.Get().Accounts[0].Refresh == "" {
		t.Fatal(err)
	}
	m.Issuer = url
	// 用户在 ChatGPT 里断开了：清掉令牌，请用户重新登录，账号编号留着。
	f.Lock()
	f.Access = ""
	f.Unlock()
	_ = cfg.Update(func(c *config.Config) { c.Accounts[0].Refresh = "old" })
	if _, err := get(""); !errors.As(err, &e) || e.Kind != llm.Fix {
		t.Fatal(err)
	}
	if a := cfg.Get().Accounts[0]; a.Refresh != "" || a.Access != "" || a.Client != "oaiapp_demo" {
		t.Fatalf("%+v", a)
	}
	m.now = time.Now
	if _, err := login(t, m, "oaiapp_demo"); err != nil {
		t.Fatal(err)
	}
	if told, err := m.Logout(t.Context(), "oaiapp_demo"); !told || err != nil || len(f.Revoked) != 1 || cfg.Get().Accounts[0].Refresh != "" {
		t.Fatal(told, err, f.Revoked)
	}
	if _, err := m.Forget(t.Context(), "oaiapp_demo"); err != nil || len(cfg.Get().Accounts) != 0 {
		t.Fatal(err)
	}
}

func TestAnswer(t *testing.T) {
	f, m, _ := setup(t)
	if _, err := login(t, m, ""); err != nil {
		t.Fatal(err)
	}
	c := m.Client("oaiapp_demo", "gpt-6.2-sol")
	l, err := c.PlanModels(t.Context())
	if err != nil || len(l) != 3 || l[0].ID != "gpt-6.2-sol" || !l[0].Best || !l[0].Vision || l[2].Vision {
		t.Fatal(l, err)
	}
	if err := c.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Answer = func(model, instr, last string) string { return "你好，" + model }
	seen := ""
	turns := []llm.Turn{{User: true, Text: "一"}, {Text: "二"}, {User: true, Text: "三", Images: [][]byte{{1, 2}}}}
	got, err := c.Talk(t.Context(), "系统提示", turns, nil, func(s string) { seen = s })
	if err != nil || got != "你好，gpt-6.2-sol" || seen != got {
		t.Fatal(got, seen, err)
	}
	in := f.Body["input"].([]any)
	part := in[2].(map[string]any)["content"].([]any)
	if f.Body["instructions"] != "系统提示" || len(in) != 3 || part[0].(map[string]any)["type"] != "input_image" || part[1].(map[string]any)["type"] != "input_text" {
		t.Fatalf("%v", f.Body)
	}
	// 令牌被提前作废：换新的再试，用户感觉不到。
	f.Access = "changed"
	if _, err := c.Talk(t.Context(), "", turns, nil, nil); err != nil {
		t.Fatal(err)
	}
	f.NoSchema = true
	if err := c.Ping(t.Context()); err != nil {
		t.Fatal("不支持固定格式时没有退回去：", err)
	}
	for id, want := range map[string]int{"subscription_sharing_usage_limit_exceeded": llm.Down, "subscription_sharing_user_not_eligible": llm.Fix} {
		var e *llm.Error
		f.Fail, f.MidFail = id, ""
		if _, err := c.Talk(t.Context(), "", turns, nil, nil); !errors.As(err, &e) || e.Kind != want {
			t.Fatal(id, err)
		}
		f.Fail, f.MidFail = "", id
		if _, err := c.Talk(t.Context(), "", turns, nil, nil); !errors.As(err, &e) || e.Kind != want {
			t.Fatal(id, err)
		}
	}
	f.MidFail = ""
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.Talk(ctx, "", turns, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

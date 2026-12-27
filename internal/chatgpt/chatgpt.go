// Package chatgpt 用 ChatGPT 账号登录，让 AI 的用量算在用户自己的 ChatGPT 套餐里，不用填密钥。
// 这是 OpenAI 给开源和本地程序的正式接口：https://developers.openai.com/siwc/token-sharing-open-source
package chatgpt

import (
	"cmp"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/llm"
	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

const (
	// Callback 是登录后浏览器回到本机的路径，登记过就不能再改。
	Callback = "/auth/callback"

	newClient = "dynamic_agent_client" // 第一次登录时用它登记，换回这个账号自己的编号
	appName   = "AY-Anime"
	usePlan   = "chatgpt.tokens.use.direct"
	scopes    = "openid profile email offline_access resource.invoke " + usePlan
	pendLife  = 15 * time.Minute
)

// Manager 负责登录、换新令牌和退出。
type Manager struct {
	Issuer, API string // 测试时替换
	Changed     func()

	cfg   *config.Store
	now   func() time.Time
	renew sync.Mutex // 换新令牌要排队：旧的用过一次就作废

	mu   sync.Mutex
	pend map[string]*pending // 按 state
}

// pending 是一次还没完成的登录。
type pending struct {
	id, nonce, verifier, redirect string
	client                        string // 重新登录时是原来的账号
	at                            time.Time
	busy                          bool
	done                          chan struct{}
	res                           Result
	err                           error
}

// Result 是登录成功的结果。
type Result struct {
	Account string `json:"account"`
	Email   string `json:"email"`
	First   bool   `json:"first"` // 第一次登录这个账号
}

// New 建立 Manager。
func New(cfg *config.Store) *Manager {
	return &Manager{Issuer: "https://auth.openai.com", API: "https://api.openai.com/v1", Changed: func() {}, cfg: cfg, now: time.Now, pend: map[string]*pending{}}
}

func find(c config.Config, client string) (config.Account, bool) {
	i := slices.IndexFunc(c.Accounts, func(a config.Account) bool { return client != "" && a.Client == client })
	if i < 0 {
		return config.Account{}, false
	}
	return c.Accounts[i], true
}

// Start 准备一次登录，返回要在浏览器里打开的网址。client 为空时登录新账号；port 是浏览器所在电脑上等着接收结果的端口。
func (m *Manager) Start(client string, port int) (id, link string, err error) {
	var a config.Account
	var host string
	err = m.cfg.Edit(func(c *config.Config) error {
		var ok bool
		if a, ok = find(*c, client); client != "" && !ok {
			return errors.New("没有这个账号")
		}
		if c.AIHost == "" {
			c.AIHost = uuid()
		}
		host = c.AIHost
		return nil
	})
	if err != nil {
		return "", "", err
	}
	p := &pending{id: rand.Text(), nonce: rand.Text(), verifier: rand.Text() + rand.Text(), client: client, at: m.now(), done: make(chan struct{}),
		redirect: fmt.Sprintf("http://127.0.0.1:%d%s", port, Callback)}
	state := rand.Text()
	sum := sha256.Sum256([]byte(p.verifier))
	q := url.Values{"client_id": {newClient}, "ext_agent_host_id": {host}, "response_type": {"code"}, "redirect_uri": {p.redirect}, "scope": {scopes}, "resource": {"https://api.openai.com/v1"},
		"state": {state}, "nonce": {p.nonce}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}}
	if client == "" {
		q.Set("agent_name_hint", appName)
	} else {
		q.Set("client_id", client)
		if a.Email != "" {
			q.Set("login_hint", a.Email)
		}
		if !a.Plan { // 上次没有同意使用套餐，要重新问一遍
			q.Set("prompt", "consent")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, x := range m.pend {
		if m.now().Sub(x.at) > pendLife {
			delete(m.pend, k)
		}
	}
	m.pend[state] = p
	return p.id, m.Issuer + "/api/accounts/authorize?" + q.Encode(), nil
}

func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// ErrWaiting 表示用户还没在浏览器里登录完。
var ErrWaiting = errors.New("还没有登录完")

// Wait 等一次登录完成。ctx 到时间还没完成时返回 ErrWaiting。
func (m *Manager) Wait(ctx context.Context, id string) (Result, error) {
	m.mu.Lock()
	var p *pending
	for _, x := range m.pend {
		if x.id == id && m.now().Sub(x.at) <= pendLife {
			p = x
		}
	}
	m.mu.Unlock()
	if p == nil {
		return Result{}, errors.New("等了太久，这次登录已经过期，请重新登录")
	}
	select {
	case <-p.done:
		return p.res, p.err
	case <-ctx.Done():
		return Result{}, ErrWaiting
	}
}

// Finish 处理浏览器带回来的结果。
func (m *Manager) Finish(ctx context.Context, q url.Values) (Result, error) {
	m.mu.Lock()
	p := m.pend[q.Get("state")]
	if p == nil || p.busy || m.now().Sub(p.at) > pendLife {
		m.mu.Unlock()
		return Result{}, errors.New("这次登录已经用过或者过期了，请回到 AY-Anime 重新登录")
	}
	p.busy = true
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second) // 浏览器页面关掉了也要做完
	defer cancel()
	p.res, p.err = m.finish(ctx, p, q)
	close(p.done)
	m.Changed()
	return p.res, p.err
}

func (m *Manager) finish(ctx context.Context, p *pending, q url.Values) (Result, error) {
	if iss := q.Get("iss"); iss != "" && iss != m.Issuer {
		return Result{}, errors.New("登录结果不是 OpenAI 发来的")
	}
	switch e := q.Get("error"); {
	case e == "access_denied":
		return Result{}, errors.New("你取消了授权，没有登录")
	case e != "":
		return Result{}, fmt.Errorf("OpenAI 没有完成登录：%s", clip(cmp.Or(q.Get("error_description"), e)))
	}
	client := q.Get("client_id")
	if p.client != "" {
		if client != "" && client != p.client {
			return Result{}, errors.New("登录的不是原来那个账号，请用“登录另一个账号”")
		}
		client = p.client
	}
	if client == "" || client == newClient || q.Get("code") == "" {
		return Result{}, errors.New("OpenAI 没有返回完整的登录结果，请重试")
	}
	t, err := m.token(ctx, url.Values{"grant_type": {"authorization_code"}, "client_id": {client}, "code": {q.Get("code")}, "code_verifier": {p.verifier}, "redirect_uri": {p.redirect}, "resource": {"https://api.openai.com/v1"}})
	if errors.Is(err, errDead) {
		return Result{}, errors.New("这次登录过期了，请重新登录")
	}
	if err != nil {
		return Result{}, err
	}
	who, err := m.verify(ctx, t.ID, client, p.nonce)
	if err != nil {
		return Result{}, err
	}
	a := config.Account{Client: client, Sub: who.Sub, Email: who.Email, Plan: true}
	m.fill(&a, t)
	first := false
	err = m.cfg.Edit(func(c *config.Config) error {
		i := slices.IndexFunc(c.Accounts, func(x config.Account) bool { return x.Client == client })
		if i < 0 {
			first = true
			c.Accounts = append(c.Accounts, a)
			return nil
		}
		if c.Accounts[i].Sub != a.Sub {
			return errors.New("登录的不是原来那个账号，请用“登录另一个账号”")
		}
		c.Accounts[i] = a
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	if !a.Plan {
		return Result{}, errors.New("登录成功了，但没有允许使用 ChatGPT 套餐。请再登录一次，并在授权页面打开“Use your ChatGPT plan”")
	}
	return Result{client, a.Email, first}, nil
}

func clip(s string) string {
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

type tokens struct {
	Access  string  `json:"access_token"`
	Refresh string  `json:"refresh_token"`
	ID      string  `json:"id_token"`
	Expires float64 `json:"expires_in"`
	Scope   *string `json:"scope"` // 没有时表示和申请的一样
}

func (m *Manager) fill(a *config.Account, t tokens) {
	a.Access, a.Renewed = config.Secret(t.Access), m.now()
	a.Expires = m.now().Add(time.Duration(cmp.Or(t.Expires, 3600)) * time.Second)
	if t.Refresh != "" {
		a.Refresh = config.Secret(t.Refresh)
	}
	if t.Scope != nil {
		a.Plan = slices.Contains(strings.Fields(*t.Scope), usePlan)
	}
}

// dead 是刷新令牌已经不能用、只能重新登录的几种错误。
var dead = []string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused", "invalid_client"}

var errDead = errors.New("登录失效")

func (m *Manager) token(ctx context.Context, form url.Values) (t tokens, err error) {
	b, code, err := m.post(ctx, "/api/accounts/oauth/token", form)
	if err != nil {
		return t, err
	}
	if code != 200 {
		var x struct {
			Error any    `json:"error"`
			Text  string `json:"error_description"`
		}
		_ = json.Unmarshal(b, &x)
		id, _ := x.Error.(string)
		if o, ok := x.Error.(map[string]any); ok {
			id, _ = o["code"].(string)
			x.Text, _ = o["message"].(string)
		}
		if slices.Contains(dead, id) {
			return t, errDead
		}
		if code == 403 {
			return t, &llm.Error{Kind: llm.Fix, Msg: "OpenAI 拒绝了登录，可能是代理所在的地区不支持"}
		}
		return t, &llm.Error{Kind: llm.Down, Msg: fmt.Sprintf("OpenAI 登录服务出错（HTTP %d）%s", code, clip(cmp.Or(x.Text, id)))}
	}
	if json.Unmarshal(b, &t) != nil || t.Access == "" {
		return t, &llm.Error{Kind: llm.Down, Msg: "OpenAI 登录服务的回应看不懂"}
	}
	return t, nil
}

func (m *Manager) post(ctx context.Context, path string, form url.Values) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.Issuer+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return send(req)
}

func send(req *http.Request) ([]byte, int, error) {
	req.Header.Set("User-Agent", netx.UserAgent)
	resp, err := netx.Client.Do(req)
	var b []byte
	if err == nil {
		defer resp.Body.Close()
		b, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	}
	if err != nil {
		return nil, 0, &llm.Error{Kind: llm.Down, Msg: netx.Friendly(req.URL.Host, err).Error()}
	}
	return b, resp.StatusCode, nil
}

type claims struct {
	Iss   string          `json:"iss"`
	Sub   string          `json:"sub"`
	Aud   json.RawMessage `json:"aud"`
	Exp   float64         `json:"exp"`
	Nonce string          `json:"nonce"`
	Email string          `json:"email"`
}

// verify 核对身份令牌的签名、签发者、用途、期限和 nonce。
func (m *Manager) verify(ctx context.Context, raw, client, nonce string) (c claims, err error) {
	bad := errors.New("OpenAI 返回的身份信息没有通过核对，请重试")
	part := strings.Split(raw, ".")
	if len(part) != 3 {
		return c, bad
	}
	var head struct{ Alg, Kid string }
	if unpack(part[0], &head) != nil || unpack(part[1], &c) != nil || head.Alg != "RS256" {
		return c, bad
	}
	sig, err := base64.RawURLEncoding.DecodeString(part[2])
	if err != nil {
		return c, bad
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Issuer+"/.well-known/jwks.json", nil)
	if err != nil {
		return c, err
	}
	b, code, err := send(req)
	if err != nil {
		return c, err
	}
	var set struct {
		Keys []struct{ Kid, Kty, N, E string }
	}
	if json.Unmarshal(b, &set); code != 200 || len(set.Keys) == 0 {
		return c, errors.New("读不到 OpenAI 的签名公钥，请重试")
	}
	sum := sha256.Sum256([]byte(part[0] + "." + part[1]))
	signed := false
	for _, k := range set.Keys {
		n, e1 := base64.RawURLEncoding.DecodeString(k.N)
		e, e2 := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kid != head.Kid || k.Kty != "RSA" || e1 != nil || e2 != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		signed = signed || rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
	}
	var one string
	var many []string
	if json.Unmarshal(c.Aud, &one) != nil {
		_ = json.Unmarshal(c.Aud, &many)
	}
	if !signed || c.Iss != m.Issuer || c.Sub == "" || c.Nonce != nonce || one != client && !slices.Contains(many, client) {
		return c, bad
	}
	if m.now().Add(-5 * time.Minute).After(time.Unix(int64(c.Exp), 0)) {
		return c, errors.New("身份信息过期了，请检查主端电脑的时间准不准")
	}
	return c, nil
}

func unpack(s string, out any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Token 返回一个账号现在能用的令牌，快到期时先换新的。old 是刚被拒绝的那个。
func (m *Manager) Token(ctx context.Context, client, old string) (string, error) {
	fresh := func() (string, error) {
		a, ok := find(m.cfg.Get(), client)
		switch {
		case !ok || a.Refresh == "" && a.Access == "":
			return "", llm.Relogin("登录失效了")
		case !a.Plan:
			return "", llm.Relogin("没有允许使用 ChatGPT 套餐")
		case string(a.Access) != old && a.Expires.Sub(m.now()) > 5*time.Minute:
			return string(a.Access), nil
		}
		return "", nil
	}
	if t, err := fresh(); t != "" || err != nil {
		return t, err
	}
	type out struct {
		t   string
		err error
	}
	ch := make(chan out, 1)
	go func() { // 换到一半不能停：新令牌没存下来，旧的又作废了，就只能重新登录
		m.renew.Lock()
		defer m.renew.Unlock()
		t, err := fresh() // 排队时可能已经有人换好了
		if t == "" && err == nil {
			t, err = m.refresh(client, old)
		}
		ch <- out{t, err}
	}()
	select {
	case o := <-ch:
		return o.t, o.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// refresh 换新令牌，调用前要拿到 m.renew。
func (m *Manager) refresh(client, stale string) (string, error) {
	a, _ := find(m.cfg.Get(), client)
	if a.Refresh == "" {
		return "", llm.Relogin("登录失效了")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	was := a.Refresh
	t, err := m.token(ctx, url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {string(was)}, "resource": {"https://api.openai.com/v1"}})
	lost := errors.Is(err, errDead)
	if err != nil && !lost {
		if a.Plan && stale != string(a.Access) && a.Expires.After(m.now()) { // 暂时换不了，手上的还没到期
			return string(a.Access), nil
		}
		return "", err
	}
	if lost {
		a.Access, a.Refresh = "", ""
	} else {
		m.fill(&a, t)
	}
	err = m.cfg.Update(func(c *config.Config) {
		for i, x := range c.Accounts {
			if x.Client == client && x.Refresh == was { // 期间重新登录或退出过的，以那次为准
				c.Accounts[i] = a
			}
		}
	})
	switch {
	case lost:
		m.Changed()
		return "", llm.Relogin("登录失效了")
	case err != nil:
		return "", err
	case !a.Plan:
		return "", llm.Relogin("没有允许使用 ChatGPT 套餐")
	}
	return t.Access, nil
}

// Client 返回用这个账号调用某个模型的客户端。
func (m *Manager) Client(account, model string) llm.Client {
	return llm.Client{Kind: llm.ChatGPT.Kind, Name: llm.ChatGPT.Name, BaseURL: m.API, Model: model,
		Token: func(ctx context.Context, old string) (string, error) { return m.Token(ctx, account, old) }}
}

// Forget 退出登录并忘掉这个账号。
func (m *Manager) Forget(ctx context.Context, client string) (bool, error) {
	told, err := m.Logout(ctx, client)
	if err != nil {
		return told, err
	}
	err = m.cfg.Update(func(c *config.Config) {
		c.Accounts = slices.DeleteFunc(c.Accounts, func(a config.Account) bool { return a.Client == client })
	})
	m.Changed()
	return told, err
}

// Logout 退出登录：让 OpenAI 作废令牌，并从本机清掉。没能通知到 OpenAI 时返回 false。
func (m *Manager) Logout(ctx context.Context, client string) (bool, error) {
	m.renew.Lock()
	defer m.renew.Unlock()
	a, _ := find(m.cfg.Get(), client)
	told := a.Refresh == ""
	for i := 0; i < 3 && !told; i++ {
		_, code, err := m.post(ctx, "/api/accounts/oauth/revoke", url.Values{"token": {string(a.Refresh)}, "token_type_hint": {"refresh_token"}, "client_id": {client}})
		told = err == nil && code == 200
		if !told && (ctx.Err() != nil || err == nil && code < 500) {
			break
		}
		if !told {
			time.Sleep(time.Duration(i+1) * time.Second)
		}
	}
	err := m.cfg.Update(func(c *config.Config) {
		for i := range c.Accounts {
			if c.Accounts[i].Client == client {
				c.Accounts[i].Access, c.Accounts[i].Refresh = "", ""
			}
		}
	})
	m.Changed()
	return told, err
}

// Keep 定期换新令牌。刷新令牌 30 天不用就会作废，AI 很久没用到时也不能让它过期。
func (m *Manager) Keep(ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		m.keep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) keep(ctx context.Context) {
	for _, a := range m.cfg.Get().Accounts {
		if a.Refresh != "" && m.now().Sub(a.Renewed) > 7*24*time.Hour {
			_, _ = m.Token(ctx, a.Client, string(a.Access))
		}
	}
}

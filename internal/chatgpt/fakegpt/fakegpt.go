// Package fakegpt 模拟 OpenAI 的登录和模型接口，只在测试和检查界面时使用。
package fakegpt

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type obj = map[string]any

// Server 是假的 OpenAI。字段在加锁后修改。
type Server struct {
	*httptest.Server
	sync.Mutex

	Email    string // 登录的账号
	Deny     bool   // 用户点了取消
	NoPlan   bool   // 用户登录了但没同意使用套餐
	BadSig   bool   // 身份令牌签名不对
	Fail     string // 不为空时回答请求返回这个错误编号
	MidFail  string // 同上，但在开始回答之后才出错
	Full     string // 这个模型的用量到了上限
	NoSchema bool   // 不支持固定的 JSON 格式
	Answer   func(model, instr, last string) string

	Auth    url.Values // 最近一次授权请求
	Body    obj        // 最近一次回答请求
	Calls   []string   // 收到的请求路径
	Revoked []string
	Access  string // 现在有效的令牌
	refresh string
	codes   map[string]url.Values
	key     *rsa.PrivateKey
	n       int
}

// New 启动一个假的服务。
func New() *Server {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	s := &Server{Email: "demo@example.com", key: k, codes: map[string]url.Values{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *Server) issue(client, nonce string) obj {
	s.n++
	s.Access, s.refresh = fmt.Sprintf("access-%d", s.n), fmt.Sprintf("refresh-%d", s.n)
	head, _ := json.Marshal(obj{"alg": "RS256", "kid": "k1"})
	body, _ := json.Marshal(obj{"iss": s.URL, "sub": "user-" + s.Email, "aud": []string{client}, "exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "email": s.Email})
	msg := b64(head) + "." + b64(body)
	sum := sha256.Sum256([]byte(msg))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
	if s.BadSig {
		sig[0] ^= 1
	}
	scope := "openid profile email offline_access resource.invoke"
	if !s.NoPlan {
		scope += " chatgpt.tokens.use.direct"
	}
	return obj{"access_token": s.Access, "refresh_token": s.refresh, "id_token": msg + "." + b64(sig), "token_type": "Bearer", "expires_in": 3600, "scope": scope}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	s.Calls = append(s.Calls, r.URL.Path)
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	oauthErr := func(id string) { reply(400, obj{"error": id}) }
	switch r.URL.Path {
	case "/.well-known/jwks.json":
		reply(200, obj{"keys": []obj{{"kid": "k1", "kty": "RSA", "alg": "RS256", "n": b64(s.key.N.Bytes()), "e": "AQAB"}}})
	case "/api/accounts/authorize":
		q := r.URL.Query()
		s.Auth = r.URL.Query()
		out := url.Values{"state": {q.Get("state")}}
		if s.Deny {
			out.Set("error", "access_denied")
		} else {
			code := fmt.Sprintf("code-%d", len(s.codes))
			client := q.Get("client_id")
			if client == "dynamic_agent_client" {
				client = "oaiapp_" + strings.Split(s.Email, "@")[0]
				out.Set("client_id", client)
			}
			q.Set("client_id", client)
			s.codes[code] = q
			out.Set("code", code)
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+out.Encode(), http.StatusFound)
	case "/api/accounts/oauth/token":
		_ = r.ParseForm()
		f := r.PostForm
		if f.Get("resource") != "https://api.openai.com/v1" || f.Get("client_id") == "dynamic_agent_client" {
			oauthErr("invalid_request")
			return
		}
		if f.Get("grant_type") == "refresh_token" {
			if f.Get("refresh_token") != s.refresh || s.refresh == "" {
				oauthErr("refresh_token_reused")
				return
			}
			reply(200, s.issue(f.Get("client_id"), ""))
			return
		}
		q := s.codes[f.Get("code")]
		delete(s.codes, f.Get("code"))
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if q == nil || q.Get("code_challenge") != b64(sum[:]) || q.Get("redirect_uri") != f.Get("redirect_uri") || q.Get("client_id") != f.Get("client_id") {
			oauthErr("invalid_grant")
			return
		}
		reply(200, s.issue(q.Get("client_id"), q.Get("nonce")))
	case "/api/accounts/oauth/revoke":
		_ = r.ParseForm()
		s.Revoked = append(s.Revoked, r.PostForm.Get("token"))
		s.Access, s.refresh = "", ""
	case "/v1/models", "/v1/responses":
		if s.Access == "" || r.Header.Get("Authorization") != "Bearer "+s.Access {
			reply(401, obj{"detail": "Unauthorized"})
			return
		}
		if r.Method == "GET" {
			reply(200, obj{"models": []obj{
				{"slug": "gpt-6.2-sol", "display_name": "GPT-6.2 Sol", "visibility": "list"},
				{"slug": "gpt-6.2-luna", "display_name": "GPT-6.2 Luna", "visibility": "list"},
				{"slug": "text-only", "display_name": "Text Only", "visibility": "list", "input_modalities": []string{"text"}},
				{"slug": "internal", "display_name": "Internal", "visibility": "hide"}}})
			return
		}
		s.respond(w, r, reply)
	default:
		http.NotFound(w, r)
	}
}

// 官方文档列出的、这条路不接受的字段。
var refused = []string{"background", "conversation", "max_output_tokens", "metadata", "previous_response_id", "prompt", "temperature", "top_p", "truncation", "user"}

func (s *Server) respond(w http.ResponseWriter, r *http.Request, reply func(int, any)) {
	b, _ := io.ReadAll(r.Body)
	var in obj
	_ = json.Unmarshal(b, &in)
	s.Body = in
	no := func(code int, id, param string) {
		reply(code, obj{"error": obj{"code": id, "param": param, "message": id}})
	}
	for k := range in {
		if slices.Contains(refused, k) {
			no(400, "subscription_sharing_unsupported_capability", k)
			return
		}
	}
	list, ok := in["input"].([]any)
	if in["store"] != false || in["stream"] != true || !ok || in["text"] != nil && s.NoSchema {
		no(400, "subscription_sharing_unsupported_capability", "text")
		return
	}
	last := ""
	for _, x := range list {
		m := x.(obj)
		if m["role"] == "system" {
			no(400, "subscription_sharing_unsupported_capability", "input")
			return
		}
		c, _ := json.Marshal(m["content"])
		last = string(c)
	}
	if in["model"] == s.Full && s.Full != "" && !strings.Contains(fmt.Sprint(in["instructions"]), "连接测试") {
		no(429, "subscription_sharing_usage_limit_exceeded", "")
		return
	}
	if s.Fail != "" {
		code := map[string]int{"subscription_sharing_usage_limit_exceeded": 429, "subscription_sharing_user_not_eligible": 403}[s.Fail]
		no(max(code, 400), s.Fail, "")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ev := func(v obj) {
		d, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v["type"], d)
		w.(http.Flusher).Flush()
	}
	ev(obj{"type": "response.created", "response": obj{"status": "in_progress"}})
	text := `{"ok":true}`
	if instr, _ := in["instructions"].(string); s.Answer != nil && !strings.Contains(instr, "连接测试") {
		model, _ := in["model"].(string)
		text = s.Answer(model, instr, last)
	}
	for l := []rune(text); len(l) > 0; {
		n := min(len(l), 8)
		ev(obj{"type": "response.output_text.delta", "delta": string(l[:n])})
		l = l[n:]
		if s.MidFail != "" {
			ev(obj{"type": "response.failed", "response": obj{"status": "failed", "error": obj{"code": s.MidFail, "message": s.MidFail}}})
			return
		}
	}
	ev(obj{"type": "response.completed", "response": obj{"status": "completed", "output": []obj{{"type": "message", "content": []obj{{"type": "output_text", "text": text}}}}}})
}

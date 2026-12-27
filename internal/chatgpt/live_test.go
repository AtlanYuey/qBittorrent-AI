package chatgpt

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
)

// TestLive 用无效的数据碰一下 OpenAI 的真实接口，看参数和错误格式和文档是否一致。设了 LIVE 才运行，不会登录任何账号。
func TestLive(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("没有设置 LIVE")
	}
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(cfg)
	_, link, err := m.Start("", 8686)
	if err != nil {
		t.Fatal(err)
	}
	link = strings.Replace(link, "agent_name_hint="+appName, "agent_name_hint=Test", 1)
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 600))
	r.Body.Close()
	to := r.Header.Get("Location")
	if i := strings.Index(to, "?"); i > 0 {
		to = to[:i]
	}
	t.Log("授权页：", r.StatusCode, to, string(b))
	if _, err := m.token(t.Context(), url.Values{"grant_type": {"refresh_token"}, "client_id": {"oaiapp_invalid"}, "refresh_token": {"invalid"}, "resource": {"https://api.openai.com/v1"}}); !errors.Is(err, errDead) {
		t.Error("无效的刷新令牌：", err)
	}
	raw, code, err := m.post(t.Context(), "/api/accounts/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {"oaiapp_invalid"}, "refresh_token": {"invalid"}, "resource": {"https://api.openai.com/v1"}})
	t.Log(code, string(raw), err)
	if _, err := m.verify(t.Context(), "e30.e30.e30", "x", "x"); err == nil {
		t.Error("假的身份令牌通过了")
	}
	b, code, err = func() ([]byte, int, error) {
		q, _ := http.NewRequest("GET", m.Issuer+"/.well-known/jwks.json", nil)
		return send(q)
	}()
	t.Log("公钥：", code, len(b), strings.Contains(string(b), `"RSA"`), err)
}

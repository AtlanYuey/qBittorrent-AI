package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
)

const (
	cookieName = "zf_session"
	sessionTTL = 90 * 24 * time.Hour
)

// auth 管理登录。会话只存哈希，文件泄露也不能直接拿来登录。
type auth struct {
	mu       sync.Mutex
	path     string
	sessions map[string]time.Time
	fails    map[string]*failure
	once     map[string]time.Time // 本机窗口用的一次性令牌
}

type failure struct {
	n     int
	until time.Time
}

func newAuth(dir string) *auth {
	a := &auth{path: filepath.Join(dir, "sessions.json"), sessions: map[string]time.Time{}, fails: map[string]*failure{}, once: map[string]time.Time{}}
	if b, err := os.ReadFile(a.path); err == nil {
		_ = json.Unmarshal(b, &a.sessions)
	}
	if a.sessions == nil {
		a.sessions = map[string]time.Time{}
	}
	return a
}

func token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hashed(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

// oneTime 生成 2 分钟内有效的一次性令牌。
func (a *auth) oneTime() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := token()
	a.once[hashed(t)] = time.Now().Add(2 * time.Minute)
	return t
}

func (a *auth) redeem(t string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	h := hashed(t)
	until, ok := a.once[h]
	delete(a.once, h)
	return ok && time.Now().Before(until)
}

func (a *auth) grant(w http.ResponseWriter) {
	t := token()
	a.mu.Lock()
	now := time.Now()
	for k, v := range a.sessions {
		if now.After(v) {
			delete(a.sessions, k)
		}
	}
	a.sessions[hashed(t)] = now.Add(sessionTTL)
	a.save()
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
}

func (a *auth) save() {
	b, _ := json.Marshal(a.sessions)
	_ = config.WriteFile(a.path, b)
}

func (a *auth) valid(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	until, ok := a.sessions[hashed(c.Value)]
	return ok && time.Now().Before(until)
}

func (a *auth) drop(r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		a.mu.Lock()
		delete(a.sessions, hashed(c.Value))
		a.save()
		a.mu.Unlock()
	}
}

// dropAll 让所有设备重新登录，改密码后调用。
func (a *auth) dropAll() {
	a.mu.Lock()
	a.sessions = map[string]time.Time{}
	a.save()
	a.mu.Unlock()
}

var errLocked = errors.New("密码错误次数太多，请稍后再试")

// check 验证密码；连续输错会锁定这个地址，时间逐次加长。
func (a *auth) check(ip, hash, pass string) error {
	a.mu.Lock()
	f := a.fails[ip]
	if f == nil {
		f = &failure{}
		a.fails[ip] = f
	}
	if time.Now().Before(f.until) {
		a.mu.Unlock()
		return errLocked
	}
	a.mu.Unlock()
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass))
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil {
		delete(a.fails, ip)
		return nil
	}
	f.n++
	if f.n >= 5 {
		f.until = time.Now().Add(min(time.Duration(1<<min(f.n-5, 6))*time.Minute, time.Hour))
	}
	return errors.New("密码不正确")
}

func clientIP(r *http.Request) net.IP {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(h)
}

func loopback(r *http.Request) bool { ip := clientIP(r); return ip != nil && ip.IsLoopback() }

// localHost 检查 Host 头，防止恶意网页通过域名重绑定访问本机接口。
func localHost(r *http.Request) bool {
	h := r.Host
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "[::1]"
}

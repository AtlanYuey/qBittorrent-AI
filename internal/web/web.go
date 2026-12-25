// Package web 提供管理界面和接口。
package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"

	"github.com/AtlanYuey/qBittorrent-AI/internal/ass"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/engine"
	"github.com/AtlanYuey/qBittorrent-AI/internal/llm"
	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
	"github.com/AtlanYuey/qBittorrent-AI/internal/qbit"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
)

//go:embed static
var static embed.FS

// Server 是网页服务。
type Server struct {
	Version string
	// Autostart 读取或设置开机自启，非 Windows 上为 nil。
	Autostart func(set *bool) bool

	cfg  *config.Store
	eng  *engine.Engine
	tg   *tg.Manager
	auth *auth
	dir  string

	mu   sync.Mutex
	srv  *http.Server
	addr string
	port int
}

// New 创建服务。
func New(dir string, cfg *config.Store, eng *engine.Engine, t *tg.Manager) *Server {
	return &Server{cfg: cfg, eng: eng, tg: t, auth: newAuth(dir), dir: dir}
}

// Listen 按设置开始监听；端口被占用时往后找。设置没变时什么都不做。
func (s *Server) Listen() error {
	c := s.cfg.Get()
	host := "127.0.0.1"
	if c.LAN {
		host = ""
	}
	want := fmt.Sprintf("%s:%d", host, c.Port)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv != nil && s.addr == want {
		return nil
	}
	old := s.srv
	if old != nil {
		// 同一端口换监听范围时要先关掉旧的。
		_ = old.Close()
		s.srv = nil
	}
	var ln net.Listener
	var err error
	port := c.Port
	for i := 0; i < 20; i++ {
		if ln, err = net.Listen("tcp", fmt.Sprintf("%s:%d", host, port)); err == nil {
			break
		}
		port++
	}
	if err != nil {
		return fmt.Errorf("端口 %d 被占用：%w", c.Port, err)
	}
	if port != c.Port {
		s.eng.Log("warn", "", "端口 %d 被其他程序占用，暂时改用 %d", c.Port, port)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	s.srv, s.addr, s.port = srv, want, port
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("网页服务停止：%v", err)
		}
	}()
	return nil
}

// Close 停止服务。
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv != nil {
		_ = s.srv.Close()
		s.srv = nil
	}
}

// LocalURL 返回本机窗口使用的地址，带一次性登录令牌。
func (s *Server) LocalURL() string {
	s.mu.Lock()
	p := s.port
	s.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d/?t=%s", p, s.auth.oneTime())
}

// LANURLs 返回局域网内其他设备可用的地址。
func (s *Server) LANURLs() []string {
	s.mu.Lock()
	p := s.port
	s.mu.Unlock()
	out := []string{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		n := strings.ToLower(i.Name)
		virtual := false
		for _, w := range []string{"vethernet", "vmware", "virtualbox", "wsl", "docker", "tun", "tap", "clash", "mihomo", "tailscale", "zerotier"} {
			virtual = virtual || strings.Contains(n, w)
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !ipn.IP.IsPrivate() {
				continue
			}
			u := fmt.Sprintf("http://%s:%d", ipn.IP, p)
			if virtual {
				out = append(out, u)
			} else {
				out = append([]string{u}, out...)
			}
		}
	}
	if h, err := os.Hostname(); err == nil && len(out) > 0 {
		out = append(out, fmt.Sprintf("http://%s:%d", h, p))
	}
	return out
}

type apiError struct {
	code int
	msg  string
}

func (e apiError) Error() string { return e.msg }

func bad(format string, a ...any) error { return apiError{400, fmt.Sprintf(format, a...)} }

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// Handler 返回全部路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	files := http.FileServerFS(sub)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if t := r.URL.Query().Get("t"); t != "" && r.URL.Path == "/" {
			if loopback(r) && s.auth.redeem(t) {
				s.auth.grant(w)
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})

	api := func(pattern string, open bool, h handler) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			// 自定义头挡住跨站请求：浏览器不允许其他网站带上它。
			if r.Method != "GET" && r.Header.Get("X-ZF") != "1" {
				reply(w, 403, map[string]string{"error": "请求被拒绝"})
				return
			}
			if !open {
				if err := s.allow(r); err != nil {
					reply(w, 401, map[string]string{"error": err.Error()})
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 25<<20)
			v, err := h(w, r)
			if err != nil {
				code := 500
				var ae apiError
				if errors.As(err, &ae) {
					code = ae.code
				}
				reply(w, code, map[string]string{"error": err.Error()})
				return
			}
			if v != nil {
				reply(w, 200, v)
			}
		})
	}
	ok := map[string]bool{"ok": true}

	api("GET /api/session", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		c := s.cfg.Get()
		return map[string]any{"in": s.allow(r) == nil, "hasPassword": c.PasswordHash != "", "local": loopback(r), "version": s.Version}, nil
	})
	api("POST /api/login", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Password string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		h := s.cfg.Get().PasswordHash
		if h == "" {
			return nil, bad("还没有设置密码，请先在小主机上设置")
		}
		if err := s.auth.check(clientIP(r).String(), h, in.Password); err != nil {
			return nil, apiError{403, err.Error()}
		}
		s.auth.grant(w)
		return ok, nil
	})
	api("POST /api/logout", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.auth.drop(r)
		return ok, nil
	})
	api("POST /api/password", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Old, New string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if len([]rune(in.New)) < 6 {
			return nil, bad("密码至少 6 位")
		}
		c := s.cfg.Get()
		// 在小主机本机上可以直接重设，忘记密码时用得上；其他设备要先输旧密码。
		if c.PasswordHash != "" && !(loopback(r) && localHost(r)) {
			if err := s.auth.check(clientIP(r).String(), c.PasswordHash, in.Old); err != nil {
				return nil, apiError{403, "原" + err.Error()}
			}
		}
		h, err := bcrypt.GenerateFromPassword([]byte(in.New), 11)
		if err != nil {
			return nil, bad("密码太长")
		}
		c.PasswordHash = string(h)
		if err := s.cfg.Set(c); err != nil {
			return nil, err
		}
		s.auth.dropAll()
		s.auth.grant(w)
		return ok, nil
	})

	api("GET /api/state", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.state(), nil })
	api("GET /api/show", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		sh := s.eng.Show(r.URL.Query().Get("id"))
		if sh == nil {
			return nil, apiError{404, "找不到这部番"}
		}
		return s.detail(sh), nil
	})
	api("GET /api/events", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.eng.Events(400), nil })
	api("GET /api/stream", false, s.stream)
	api("GET /api/image", false, s.image)
	api("GET /api/font", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := fontPath()
		if p == "" {
			return nil, apiError{404, "这台电脑上没有字体文件"}
		}
		w.Header().Set("Content-Type", "font/ttf")
		w.Header().Set("Cache-Control", "private, max-age=2592000")
		http.ServeFile(w, r, p)
		return nil, nil
	})
	api("GET /api/dirs", false, dirs)

	api("POST /api/command", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Text string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		return s.eng.Command(r.Context(), in.Text)
	})
	api("POST /api/add", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			ID    int
			Typed string
			From  float64
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		sh, err := s.eng.Add(r.Context(), in.ID, in.Typed, in.From)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": sh.ID, "name": sh.Name}, nil
	})
	api("POST /api/show/{act}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			ID, Key string
			Files   bool
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		switch r.PathValue("act") {
		case "check":
			s.eng.CheckNow(in.ID)
		case "pause":
			s.eng.Pause(in.ID, true)
		case "resume":
			s.eng.Pause(in.ID, false)
		case "switch":
			return ok, s.eng.Switch(in.ID, in.Key)
		case "remove":
			return ok, s.eng.Remove(r.Context(), in.ID, in.Files)
		default:
			return nil, apiError{404, "没有这个操作"}
		}
		return ok, nil
	})
	api("POST /api/ep/{act}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			ID, Name string
			N        float64
			Ms       int
			Data     []byte
		}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		switch r.PathValue("act") {
		case "redo":
			return ok, s.eng.Redo(r.Context(), in.ID, in.N, false)
		case "other":
			return ok, s.eng.Redo(r.Context(), in.ID, in.N, true)
		case "shift":
			return ok, s.eng.ShiftSub(in.ID, in.N, in.Ms)
		case "othersub":
			return ok, s.eng.OtherSub(r.Context(), in.ID, in.N)
		case "upload":
			return ok, s.eng.UploadSub(in.ID, in.N, filepath.Base(in.Name), in.Data)
		}
		return nil, apiError{404, "没有这个操作"}
	})
	api("POST /api/restyle", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		n, err := s.eng.Restyle()
		return map[string]int{"count": n}, err
	})

	api("GET /api/config", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.public(), nil })
	api("POST /api/config", false, s.saveConfig)
	api("POST /api/test/{what}", false, s.test)
	api("POST /api/tg/{act}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Password string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		switch r.PathValue("act") {
		case "login":
			c := s.cfg.Get().TG
			if c.APIID == 0 || c.APIHash == "" {
				return nil, bad("请先填写并保存 api_id 和 api_hash")
			}
			s.tg.BeginLogin()
		case "password":
			s.tg.Password(in.Password)
		case "logout":
			return ok, s.tg.Logout(r.Context())
		default:
			return nil, apiError{404, "没有这个操作"}
		}
		return ok, nil
	})
	api("GET /api/tg/qr", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		q := s.tg.Status().QR
		if q == "" {
			return nil, apiError{404, "现在没有二维码"}
		}
		b, err := qrcode.Encode(q, qrcode.Medium, 520)
		if err != nil {
			return nil, err
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
		return nil, nil
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}

// allow 判断请求是否已授权。没设密码前只允许小主机本机访问。
func (s *Server) allow(r *http.Request) error {
	if s.cfg.Get().PasswordHash == "" {
		if loopback(r) && localHost(r) {
			return nil
		}
		return errors.New("请先在小主机上打开追番助手并设置访问密码")
	}
	if s.auth.valid(r) {
		return nil
	}
	return errors.New("请先登录")
}

func read(r *http.Request, v any) error {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return bad("内容太大")
	}
	if len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return bad("请求格式不对")
	}
	return nil
}

type epView struct {
	N        float64      `json:"n"`
	Label    string       `json:"label"`
	Name     string       `json:"name"`
	Air      string       `json:"air"`
	State    string       `json:"state"` // 比引擎多一个 future（未播出）
	Note     string       `json:"note"`
	Title    string       `json:"title"`
	Fallback bool         `json:"fallback"`
	Adopted  bool         `json:"adopted"`
	Batch    bool         `json:"batch"`
	File     string       `json:"file"`
	Sub      engine.Sub   `json:"sub"`
	Live     *engine.Live `json:"live"`
}

func (s *Server) eps(sh *engine.Show) []epView {
	var out []epView
	seen := map[string]bool{}
	today := time.Now().Format("2006-01-02")
	view := func(n float64, name, air string) epView {
		v := epView{N: n, Label: engine.EpLabel(n), Name: name, Air: air, State: engine.EpWaiting}
		if air > today {
			v.State = "future"
		}
		if x := sh.Eps[engine.EpKey(n)]; x != nil {
			if x.State != engine.EpWaiting || x.Note != "" {
				v.State = x.State
			}
			v.Note, v.Title, v.Fallback, v.Adopted, v.Batch, v.Sub = x.Note, x.Title, x.Fallback, x.Adopted, x.Batch, x.Sub
			if x.Video != "" {
				v.File = filepath.Base(x.Video)
			}
			if l, ok := s.eng.LiveOf(x.Hash); ok && x.Hash != "" {
				v.Live = &l
			}
		}
		return v
	}
	for _, x := range sh.Subject.Episodes {
		seen[engine.EpKey(x.Ep)] = true
		if x.Ep >= sh.From {
			out = append(out, view(x.Ep, x.NameCN, x.AirDate))
		}
	}
	for _, x := range sh.Sorted() {
		if !seen[engine.EpKey(x.N)] {
			out = append(out, view(x.N, "", ""))
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].N < out[b].N })
	return out
}

func brief(sh *engine.Show) map[string]any {
	m := map[string]any{"id": sh.ID, "name": sh.Name, "origin": sh.Subject.Name, "image": sh.Subject.Image, "dir": sh.Dir, "paused": sh.Paused,
		"finished": sh.Finished, "pinned": sh.Pinned, "note": sh.Note, "lastCheck": sh.LastCheck, "nextCheck": sh.NextCheck, "total": sh.Subject.Total, "date": sh.Subject.Date}
	if sh.Primary != nil {
		m["source"] = sh.Primary
	}
	return m
}

func (s *Server) state() any {
	c := s.cfg.Get()
	shows := []map[string]any{}
	for _, sh := range s.eng.Shows() {
		m := brief(sh)
		m["eps"] = s.eps(sh)
		shows = append(shows, m)
	}
	ev := s.eng.Events(6)
	return map[string]any{"shows": shows, "health": s.eng.Health(), "tg": s.tg.Status(), "events": ev, "lan": s.LANURLs(), "lanOn": c.LAN,
		"setup": map[string]bool{"root": c.Root != "", "password": c.PasswordHash != "", "tgKey": c.TG.APIID != 0 && c.TG.APIHash != "", "ai": s.eng.LLM().Enabled()},
		"proxy": netx.ProxyLabel(), "version": s.Version, "host": hostname()}
}

func hostname() string { h, _ := os.Hostname(); return h }

func (s *Server) detail(sh *engine.Show) any {
	m := brief(sh)
	m["eps"] = s.eps(sh)
	m["tracks"] = sh.Tracks
	m["summary"] = sh.Subject.Summary
	m["season"] = sh.Season
	return m
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) (any, error) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, errors.New("不支持实时刷新")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ch, stop := s.eng.Subscribe()
	defer stop()
	send := func(x string) bool {
		_, err := io.WriteString(w, x)
		f.Flush()
		return err == nil
	}
	if !send("data: hi\n\n") {
		return nil, nil
	}
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil, nil
		case <-beat.C:
			if !send(": \n\n") {
				return nil, nil
			}
		case <-ch:
			if !send("data: change\n\n") {
				return nil, nil
			}
			time.Sleep(time.Second)
		}
	}
}

// image 代为读取 Bangumi 的封面并缓存，这样局域网里没有代理的设备也能看到。
func (s *Server) image(w http.ResponseWriter, r *http.Request) (any, error) {
	raw := r.URL.Query().Get("u")
	u, err := url.Parse(raw)
	if err != nil || u.Host != "lain.bgm.tv" {
		return nil, bad("不支持的图片地址")
	}
	u.Scheme = "https"
	h := sha256.Sum256([]byte(u.String()))
	p := filepath.Join(s.dir, "covers", hex.EncodeToString(h[:12]))
	b, err := os.ReadFile(p)
	if err != nil {
		if b, err = netx.Get(r.Context(), u.String()); err != nil {
			return nil, apiError{502, err.Error()}
		}
		if len(b) < 8<<20 {
			_ = config.WriteFile(p, b)
		}
	}
	t := http.DetectContentType(b)
	if !strings.HasPrefix(t, "image/") {
		return nil, apiError{502, "不是图片"}
	}
	w.Header().Set("Content-Type", t)
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	_, _ = w.Write(b)
	return nil, nil
}

// FontName 是随程序附带的字幕字体，来自 https://github.com/AtlanYuey/AY-Fonts（SIL OFL 1.1）。
const FontName = "AtlanYuey Sans R SC SemiBold"

// fontPath 找随程序安装的字体文件，供其他电脑下载和网页预览。
func fontPath() string {
	const file = "AtlanYueySansRSC-SemiBold.ttf"
	var l []string
	if exe, err := os.Executable(); err == nil {
		l = append(l, filepath.Join(filepath.Dir(exe), "fonts", file))
	}
	if w := os.Getenv("WINDIR"); w != "" {
		l = append(l, filepath.Join(w, "Fonts", file))
	}
	for _, p := range l {
		if x, err := os.Stat(p); err == nil && !x.IsDir() {
			return p
		}
	}
	return ""
}

// dirs 列出文件夹，供选择保存位置。
func dirs(_ http.ResponseWriter, r *http.Request) (any, error) {
	p := r.URL.Query().Get("path")
	out := struct {
		Path   string   `json:"path"`
		Parent string   `json:"parent"`
		Dirs   []string `json:"dirs"`
	}{Dirs: []string{}}
	if p == "" && runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if _, err := os.Stat(d); err == nil {
				out.Dirs = append(out.Dirs, d)
			}
		}
		return out, nil
	}
	if p == "" {
		p = "/"
	}
	if !filepath.IsAbs(p) {
		return nil, bad("请填写完整路径")
	}
	p = filepath.Clean(p)
	l, err := os.ReadDir(p)
	if err != nil {
		return nil, bad("打不开这个文件夹")
	}
	out.Path = p
	if d := filepath.Dir(p); d != p {
		out.Parent = d
	}
	for _, x := range l {
		if x.IsDir() && !strings.HasPrefix(x.Name(), ".") && !strings.HasPrefix(x.Name(), "$") {
			out.Dirs = append(out.Dirs, filepath.Join(p, x.Name()))
		}
	}
	return out, nil
}

// public 返回设置，去掉所有机密，只说明有没有填过。
func (s *Server) public() any {
	c := s.cfg.Get()
	has := map[string]bool{"qbPass": c.QB.Pass != "", "qbKey": c.QB.Key != "", "tgHash": c.TG.APIHash != "", "llmKey": c.LLM.Key != "", "password": c.PasswordHash != ""}
	c.QB.Pass, c.QB.Key, c.TG.APIHash, c.LLM.Key, c.PasswordHash = "", "", "", "", ""
	m := map[string]any{"config": c, "has": has, "sites": source.Sites, "defaultLook": ass.DefaultLook(), "tg": s.tg.Status(), "lan": s.LANURLs(), "proxyNow": netx.ProxyLabel()}
	if fontPath() != "" {
		m["font"] = FontName
	}
	if s.Autostart != nil {
		m["autostart"] = s.Autostart(nil)
	}
	return m
}

// merge 把界面传来的设置合并到现有设置：机密留空表示不改。
func (s *Server) merge(r *http.Request) (config.Config, map[string]json.RawMessage, error) {
	old := s.cfg.Get()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return old, nil, bad("内容太大")
	}
	var in struct {
		Config    config.Config
		Clear     []string
		Autostart *bool
	}
	in.Config = s.cfg.Get()
	in.Config.QB.Pass, in.Config.QB.Key, in.Config.TG.APIHash, in.Config.LLM.Key = "", "", "", ""
	if err := json.Unmarshal(b, &in); err != nil {
		return old, nil, bad("设置格式不对：%v", err)
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(b, &raw)
	c := in.Config
	c.PasswordHash = old.PasswordHash
	keep := func(name string, dst *config.Secret, prev config.Secret) {
		for _, x := range in.Clear {
			if x == name {
				*dst = ""
				return
			}
		}
		if *dst == "" {
			*dst = prev
		}
	}
	keep("qbPass", &c.QB.Pass, old.QB.Pass)
	keep("qbKey", &c.QB.Key, old.QB.Key)
	keep("tgHash", &c.TG.APIHash, old.TG.APIHash)
	keep("llmKey", &c.LLM.Key, old.LLM.Key)
	// 接口地址变了就不能沿用旧密钥，免得把密钥发给别的服务。
	if c.LLM.BaseURL != old.LLM.BaseURL && c.LLM.Key == old.LLM.Key && old.LLM.Key != "" {
		return old, nil, bad("AI 接口地址改了，请重新填写密钥")
	}
	c.QB.URL = strings.TrimSpace(c.QB.URL)
	c.Root = strings.TrimSpace(c.Root)
	if c.Root != "" {
		c.Root = filepath.Clean(c.Root)
	}
	c.TG.APIHash = config.Secret(strings.TrimSpace(string(c.TG.APIHash)))
	c.LLM.Key = config.Secret(strings.TrimSpace(string(c.LLM.Key)))
	return c, raw, nil
}

func (s *Server) saveConfig(w http.ResponseWriter, r *http.Request) (any, error) {
	old := s.cfg.Get()
	c, raw, err := s.merge(r)
	if err != nil {
		return nil, err
	}
	if err := c.Check(); err != nil {
		return nil, bad("%s", err.Error())
	}
	if c.Root != "" && c.Root != old.Root {
		if err := os.MkdirAll(c.Root, 0o755); err != nil {
			return nil, bad("无法使用这个保存位置：%v", err)
		}
	}
	if c.Proxy != old.Proxy {
		if err := netx.SetProxy(c.Proxy.Mode, c.Proxy.URL); err != nil {
			return nil, bad("%s", err.Error())
		}
	}
	if err := s.cfg.Set(c); err != nil {
		return nil, err
	}
	if c.Proxy != old.Proxy {
		go s.tg.Restart(c.TG.APIID, string(c.TG.APIHash))
	} else if c.TG != old.TG {
		go s.tg.Start(c.TG.APIID, string(c.TG.APIHash))
	}
	if s.Autostart != nil {
		if v, ok := raw["autostart"]; ok {
			on := string(v) == "true"
			s.Autostart(&on)
		}
	}
	out := map[string]any{"ok": true}
	if c.Port != old.Port || c.LAN != old.LAN {
		// 等这次回复发出去再换监听。
		time.AfterFunc(500*time.Millisecond, func() {
			if err := s.Listen(); err != nil {
				s.eng.Log("error", "", "%v", err)
			}
		})
		out["reopen"] = strconv.Itoa(c.Port)
	}
	s.eng.CheckNow("")
	return out, nil
}

// test 用界面上还没保存的设置测试连接。
func (s *Server) test(w http.ResponseWriter, r *http.Request) (any, error) {
	c, _, err := s.merge(r)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	switch r.PathValue("what") {
	case "qb":
		q := qbit.New(c.QB.URL, c.QB.User, string(c.QB.Pass), string(c.QB.Key))
		v, err := q.Version(ctx)
		if err != nil {
			return nil, bad("%s", err.Error())
		}
		p, _ := q.DefaultSavePath(ctx)
		return map[string]string{"text": "连接成功，版本 " + v, "path": p}, nil
	case "ai":
		l := llm.Client{Kind: c.LLM.Kind, BaseURL: c.LLM.BaseURL, Key: string(c.LLM.Key), Model: c.LLM.Model}
		if err := l.Ping(ctx); err != nil {
			return nil, bad("%s", err.Error())
		}
		return map[string]string{"text": "AI 可用"}, nil
	case "sites":
		res := map[string]string{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, x := range source.Sites {
			wg.Add(1)
			go func() {
				defer wg.Done()
				l, errs := source.Fetch(ctx, source.Query{Names: []string{"1080p"}}, func(n string) bool { return n == x })
				msg := fmt.Sprintf("正常，读到 %d 条", len(l))
				if errs[x] != nil {
					msg = errs[x].Error()
				} else if len(l) == 0 {
					msg = "能连上，但没有内容"
				}
				mu.Lock()
				res[x] = msg
				mu.Unlock()
			}()
		}
		wg.Wait()
		return map[string]any{"sites": res}, nil
	}
	return nil, apiError{404, "没有这个测试"}
}

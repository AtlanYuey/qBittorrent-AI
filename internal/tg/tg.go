// Package tg 用用户自己的 Telegram 账号读取字幕频道。
package tg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// Status 是给界面看的登录状态。
type Status struct {
	State string `json:"state"` // off、connecting、login、qr、password、ready、error
	User  string `json:"user"`
	QR    string `json:"-"` // tg://login 链接，界面里画成二维码
	Error string `json:"error"`
}

// File 是频道里的一个字幕文件。
type File struct {
	Channel string
	MsgID   int
	Date    time.Time
	Name    string
	Size    int64
	Parsed  Name
	doc     *tg.Document
}

// Manager 管理连接、登录和下载。
type Manager struct {
	path string

	mu     sync.Mutex
	st     Status
	api    *tg.Client
	cancel context.CancelFunc
	done   chan struct{}
	login  chan struct{}
	pw     chan string
	peers  map[string]*tg.InputPeerChannel
	rate   time.Time
	id     int
	hash   string
}

// New 创建管理器，dir 是数据目录。
func New(dir string) *Manager {
	return &Manager{path: filepath.Join(dir, "telegram.session"), st: Status{State: "off"}, peers: map[string]*tg.InputPeerChannel{}}
}

// Status 返回当前状态。
func (m *Manager) Status() Status { m.mu.Lock(); defer m.mu.Unlock(); return m.st }

// Ready 表示已登录。
func (m *Manager) Ready() bool { return m.Status().State == "ready" }

func (m *Manager) set(f func(*Status)) { m.mu.Lock(); f(&m.st); m.mu.Unlock() }

type storage struct{ path string }

func (s storage) LoadSession(context.Context) ([]byte, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p, err := config.Unprotect(b)
	if err != nil {
		return nil, session.ErrNotFound
	}
	return p, nil
}

func (s storage) StoreSession(_ context.Context, b []byte) error {
	p, err := config.Protect(b)
	if err != nil {
		return err
	}
	return config.WriteFile(s.path, p)
}

// Start 用指定的 api_id / api_hash 连接；参数没变且已在运行时什么都不做。
func (m *Manager) Start(id int, hash string) {
	m.mu.Lock()
	same := m.cancel != nil && m.id == id && m.hash == hash
	m.mu.Unlock()
	if same {
		return
	}
	m.Restart(id, hash)
}

// Restart 断开后重新连接（改了代理时用）。
func (m *Manager) Restart(id int, hash string) {
	m.Stop()
	if id == 0 || hash == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.id, m.hash, m.cancel, m.done = id, hash, cancel, make(chan struct{})
	m.login, m.pw = make(chan struct{}, 1), make(chan string, 1)
	m.st = Status{State: "connecting"}
	m.peers = map[string]*tg.InputPeerChannel{}
	done := m.done
	m.mu.Unlock()
	go func() {
		defer close(done)
		for wait := 5 * time.Second; ; wait = min(wait*2, 5*time.Minute) {
			began := time.Now()
			err := m.run(ctx, id, hash)
			if ctx.Err() != nil {
				return
			}
			m.set(func(s *Status) { s.State, s.QR, s.Error = "error", "", explain(err) })
			m.mu.Lock()
			m.api = nil
			m.mu.Unlock()
			if time.Since(began) > 10*time.Minute {
				wait = 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
}

// Stop 断开连接，保留登录。
func (m *Manager) Stop() {
	m.mu.Lock()
	c, d := m.cancel, m.done
	m.cancel, m.api = nil, nil
	m.mu.Unlock()
	if c != nil {
		c()
		select {
		case <-d:
		case <-time.After(8 * time.Second):
		}
	}
	m.set(func(s *Status) { *s = Status{State: "off"} })
}

func explain(err error) string {
	switch {
	case err == nil:
		return "连接断开"
	case tgerr.Is(err, "API_ID_INVALID", "API_ID_PUBLISHED_FLOOD"):
		return "api_id 或 api_hash 不正确"
	case tgerr.Is(err, "PASSWORD_HASH_INVALID"):
		return "两步验证密码不正确，请重新扫码"
	case tgerr.Is(err, "AUTH_KEY_UNREGISTERED", "SESSION_REVOKED"):
		return "登录已失效，请重新登录"
	}
	if d, ok := tgerr.AsFloodWait(err); ok {
		return fmt.Sprintf("Telegram 要求等待 %s 后再试", d.Round(time.Second))
	}
	s := err.Error()
	if len(s) > 160 {
		s = s[len(s)-160:]
	}
	return "连接 Telegram 失败，请检查代理：" + s
}

func (m *Manager) run(ctx context.Context, id int, hash string) error {
	disp := tg.NewUpdateDispatcher()
	logged := qrlogin.OnLoginToken(disp)
	client := telegram.NewClient(id, hash, telegram.Options{
		SessionStorage: storage{m.path},
		UpdateHandler:  disp,
		Resolver:       dcs.Plain(dcs.PlainOptions{Dial: netx.DialContext}),
		Device:         telegram.DeviceConfig{DeviceModel: "AY-Anime", SystemVersion: "Windows", AppVersion: "2.0", LangCode: "zh", SystemLangCode: "zh-CN"},
	})
	return client.Run(ctx, func(ctx context.Context) error {
		s, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		for !s.Authorized {
			m.set(func(s *Status) { s.State, s.QR = "login", "" })
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-m.login:
			}
			m.set(func(s *Status) { s.State, s.Error = "connecting", "" })
			// 二维码几十秒换一次，由库自动刷新；5 分钟没人扫就停下。
			qctx, stop := context.WithTimeout(ctx, 5*time.Minute)
			_, err := client.QR().Auth(qctx, logged, func(_ context.Context, t qrlogin.Token) error {
				m.set(func(s *Status) { s.State, s.QR = "qr", t.URL() })
				return nil
			})
			stop()
			if tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
				for {
					m.set(func(s *Status) { s.State, s.QR = "password", "" })
					var p string
					select {
					case <-ctx.Done():
						return ctx.Err()
					case p = <-m.pw:
					}
					if _, err = client.Auth().Password(ctx, p); err == nil {
						break
					}
					m.set(func(s *Status) { s.Error = "两步验证密码不正确" })
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				msg := explain(err)
				if errors.Is(err, context.DeadlineExceeded) {
					msg = "二维码已过期，请重新获取"
				}
				m.set(func(s *Status) { s.Error = msg })
				continue
			}
			if s, err = client.Auth().Status(ctx); err != nil {
				return err
			}
		}
		name := ""
		if s.User != nil {
			name = strings.TrimSpace(s.User.FirstName + " " + s.User.LastName)
		}
		m.mu.Lock()
		m.api = client.API()
		m.st = Status{State: "ready", User: name}
		m.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	})
}

// BeginLogin 开始扫码登录。
func (m *Manager) BeginLogin() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.login != nil {
		select {
		case m.login <- struct{}{}:
		default:
		}
	}
}

// Password 提交两步验证密码。
func (m *Manager) Password(p string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.State == "password" {
		m.st.Error = ""
		select {
		case m.pw <- p:
		default:
		}
	}
}

// Logout 退出账号并删除本机的登录凭证。
func (m *Manager) Logout(ctx context.Context) error {
	m.mu.Lock()
	api, id, hash := m.api, m.id, m.hash
	m.mu.Unlock()
	var err error
	if api != nil {
		_, err = api.AuthLogOut(ctx)
	}
	m.Stop()
	if e := os.Remove(m.path); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	m.Restart(id, hash)
	return err
}

// Channel 从 “@名字”、“t.me/名字” 里取频道名。
func Channel(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "t.me/"), "s/")
	s, _, _ = strings.Cut(strings.TrimPrefix(s, "@"), "/")
	s, _, _ = strings.Cut(s, "?")
	return s
}

func (m *Manager) client() (*tg.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.api == nil {
		return nil, errors.New("Telegram 还没有登录")
	}
	return m.api, nil
}

// 两次请求之间至少隔 1 秒，避免触发 Telegram 的频率限制。
func (m *Manager) pace(ctx context.Context) error {
	m.mu.Lock()
	now := time.Now()
	at := m.rate
	if at.Before(now) {
		at = now
	}
	m.rate = at.Add(time.Second)
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(at)):
		return nil
	}
}

func (m *Manager) peer(ctx context.Context, api *tg.Client, ch string) (*tg.InputPeerChannel, error) {
	m.mu.Lock()
	p := m.peers[ch]
	m.mu.Unlock()
	if p != nil {
		return p, nil
	}
	if err := m.pace(ctx); err != nil {
		return nil, err
	}
	r, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: ch})
	if err != nil {
		if tgerr.Is(err, "USERNAME_NOT_OCCUPIED", "USERNAME_INVALID") {
			return nil, fmt.Errorf("找不到 Telegram 频道 @%s", ch)
		}
		return nil, err
	}
	for _, c := range r.Chats {
		if x, ok := c.(*tg.Channel); ok {
			p = &tg.InputPeerChannel{ChannelID: x.ID, AccessHash: x.AccessHash}
			m.mu.Lock()
			m.peers[ch] = p
			m.mu.Unlock()
			return p, nil
		}
	}
	return nil, fmt.Errorf("@%s 不是频道", ch)
}

func files(ch string, r tg.MessagesMessagesClass) []File {
	mod, ok := r.AsModified()
	if !ok {
		return nil
	}
	var out []File
	for _, x := range mod.GetMessages() {
		msg, ok := x.(*tg.Message)
		if !ok {
			continue
		}
		md, ok := msg.Media.(*tg.MessageMediaDocument)
		if !ok {
			continue
		}
		d, ok := md.Document.AsNotEmpty()
		if !ok {
			continue
		}
		for _, a := range d.Attributes {
			if n, ok := a.(*tg.DocumentAttributeFilename); ok {
				out = append(out, File{Channel: ch, MsgID: msg.ID, Date: time.Unix(int64(msg.Date), 0), Name: n.FileName, Size: d.Size, Parsed: ParseName(n.FileName), doc: d})
			}
		}
	}
	return out
}

// Search 在频道里搜文件，按 queries 逐个尝试并合并。
func (m *Manager) Search(ctx context.Context, channels, queries []string, since time.Time) ([]File, error) {
	api, err := m.client()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []File
	for _, raw := range channels {
		ch := Channel(raw)
		if ch == "" {
			continue
		}
		p, err := m.peer(ctx, api, ch)
		if err != nil {
			return out, wrap(err)
		}
		for _, q := range queries {
			if err := m.pace(ctx); err != nil {
				return out, err
			}
			req := &tg.MessagesSearchRequest{Peer: p, Q: q, Filter: &tg.InputMessagesFilterDocument{}, Limit: 100}
			if !since.IsZero() {
				req.MinDate = int(since.Unix())
			}
			r, err := api.MessagesSearch(ctx, req)
			if err != nil {
				return out, wrap(err)
			}
			for _, f := range files(ch, r) {
				k := fmt.Sprint(ch, f.MsgID)
				if !seen[k] {
					seen[k] = true
					out = append(out, f)
				}
			}
		}
	}
	return out, nil
}

func wrap(err error) error {
	if d, ok := tgerr.AsFloodWait(err); ok {
		return fmt.Errorf("Telegram 限制了请求频率，%s 后再试", d.Round(time.Second))
	}
	return err
}

// Find 找某一集的字幕，按 Rank 从好到差排序。
func (m *Manager) Find(ctx context.Context, channels []string, w Want, queries []string, since time.Time, videoSource string) ([]File, error) {
	all, err := m.Search(ctx, channels, queries, since)
	var out []File
	for _, f := range all {
		if w.Match(f.Parsed) {
			out = append(out, f)
		}
	}
	SortFiles(out, videoSource)
	if len(out) > 0 {
		return out, nil
	}
	return nil, err
}

// SortFiles 排序：Rank 高的在前，同分时新的在前。
func SortFiles(l []File, videoSource string) {
	sort.SliceStable(l, func(a, b int) bool {
		x, y := Rank(l[a].Parsed, videoSource), Rank(l[b].Parsed, videoSource)
		if x != y {
			return x > y
		}
		return l[a].MsgID > l[b].MsgID
	})
}

// Download 下载一个字幕文件。
func (m *Manager) Download(ctx context.Context, f File) ([]byte, error) {
	if f.Size > 20<<20 {
		return nil, errors.New("字幕文件异常大，已跳过")
	}
	api, err := m.client()
	if err != nil {
		return nil, err
	}
	if err := m.pace(ctx); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if _, err := downloader.NewDownloader().Download(api, f.doc.AsInputDocumentFileLocation("")).Stream(ctx, &b); err != nil {
		return nil, wrap(err)
	}
	return b.Bytes(), nil
}

// SendSelf 给自己的“收藏夹”发一条消息，用作通知。
func (m *Manager) SendSelf(ctx context.Context, text string) error {
	api, err := m.client()
	if err != nil {
		return err
	}
	_, err = message.NewSender(api).Self().Text(ctx, text)
	return err
}

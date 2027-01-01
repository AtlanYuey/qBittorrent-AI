// Package netx 统一处理代理和 HTTP 请求。
package netx

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"
)

const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AY-Anime/2.5"

var (
	current  atomic.Pointer[url.URL]
	fixed    atomic.Bool  // true 表示用户指定了代理或不用代理
	lastRead atomic.Int64 // 上次读取系统代理的时间
)

// proxyNow 返回当前代理。跟随系统时每 20 秒重读一次，代理软件开关后不用重启程序。
func proxyNow() *url.URL {
	if !fixed.Load() {
		now := time.Now().Unix()
		if last := lastRead.Load(); now-last >= 20 && lastRead.CompareAndSwap(last, now) {
			current.Store(systemProxy())
		}
	}
	return current.Load()
}

// SetProxy 设置访问外网用的代理。mode 为 "system"、"none" 或 "custom"。
func SetProxy(mode, custom string) error {
	switch mode {
	case "none":
		fixed.Store(true)
		current.Store(nil)
		return nil
	case "custom":
		u, err := parseProxy(custom)
		if err != nil {
			return err
		}
		fixed.Store(true)
		current.Store(u)
		return nil
	default:
		fixed.Store(false)
		current.Store(systemProxy())
		return nil
	}
}

// ProxyLabel 返回当前代理地址，未使用代理时为空。
func ProxyLabel() string {
	if u := proxyNow(); u != nil {
		return u.Scheme + "://" + u.Host
	}
	return ""
}

func parseProxy(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("代理地址为空")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("代理地址无效：%s", s)
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
		return u, nil
	}
	return nil, fmt.Errorf("不支持的代理类型：%s", u.Scheme)
}

// local 判断是不是本机或局域网地址，这些不走代理。
func local(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") || !strings.ContainsAny(host, ".:") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

func transport(wait time.Duration) *http.Transport {
	return &http.Transport{
		Proxy: func(r *http.Request) (*url.URL, error) {
			if local(r.URL.Hostname()) {
				return nil, nil
			}
			return proxyNow(), nil
		},
		DialContext:           (&net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   12 * time.Second,
		ResponseHeaderTimeout: wait,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConnsPerHost:   4,
		ForceAttemptHTTP2:     true,
	}
}

var (
	// Client 访问外网（会走代理）。
	Client = &http.Client{Timeout: 40 * time.Second, Transport: transport(30 * time.Second)}
	// Slow 给回答很慢的服务用（AI 边想边说），总时长由 ctx 控制。
	Slow = &http.Client{Transport: transport(3 * time.Minute)}
)

// Get 请求一个地址，5xx 和网络错误会重试两次。
func Get(ctx context.Context, u string) ([]byte, error) {
	var last error
	for i := 0; i < 3; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(i) * 1500 * time.Millisecond):
			}
		}
		b, retry, err := once(ctx, u)
		if err == nil {
			return b, nil
		}
		last = err
		if !retry {
			break
		}
	}
	return nil, last
}

func once(ctx context.Context, u string) (body []byte, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, Friendly(req.URL.Host, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, true, Friendly(req.URL.Host, err)
	}
	if resp.StatusCode/100 != 2 {
		return nil, resp.StatusCode >= 500, statusError(resp)
	}
	return b, false, nil
}

// StatusError 是站点返回的非 2xx 状态。
type StatusError struct {
	Host  string
	Code  int
	After time.Duration // 对方要求多久以后再来，没说时为 0
}

func statusError(r *http.Response) *StatusError {
	return &StatusError{Host: r.Request.URL.Host, Code: r.StatusCode, After: RetryAfter(r.Header)}
}

// RetryAfter 返回对方要求多久以后再来，没说时为 0。
func RetryAfter(h http.Header) time.Duration {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t))
	}
	return 0
}

// Open 请求一次，不重试，返回可以边下边读的内容。
func Open(ctx context.Context, u string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, Friendly(req.URL.Host, err)
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, statusError(resp)
	}
	return resp.Body, nil
}

// OpenJSON 请求一次并解析 JSON，不重试。
func OpenJSON(ctx context.Context, u string, out any) error {
	b, err := Open(ctx, u)
	if err != nil {
		return err
	}
	defer b.Close()
	if err := json.NewDecoder(io.LimitReader(b, 32<<20)).Decode(out); err != nil {
		return fmt.Errorf("%s 返回的内容读不懂", hostOf(u))
	}
	return nil
}

func hostOf(u string) string {
	if x, err := url.Parse(u); err == nil {
		return x.Host
	}
	return u
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s 返回 HTTP %d", e.Host, e.Code) }

// Friendly 把网络错误变成好懂的说法。
func Friendly(host string, err error) error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Errorf("连接 %s 超时，请检查网络或代理", host)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err // 去掉冗长的地址
	}
	var de *net.DNSError
	if errors.As(err, &de) {
		return fmt.Errorf("找不到 %s，可能是网络断了，或者需要代理", host)
	}
	if s := err.Error(); strings.Contains(s, "refused") {
		return fmt.Errorf("%s 拒绝了连接", host)
	} else if strings.Contains(s, "reset by peer") || strings.Contains(s, "forcibly closed") || s == "EOF" || strings.HasSuffix(s, "unexpected EOF") {
		return fmt.Errorf("和 %s 的连接被中断，可能需要代理", host)
	} else if strings.Contains(s, "certificate") {
		return fmt.Errorf("%s 的安全证书有问题", host)
	} else if len(s) > 120 {
		err = errors.New(strings.ToValidUTF8(s[:120], "") + "…")
	}
	return fmt.Errorf("连接 %s 失败：%w", host, err)
}

// GetJSON 请求并解析 JSON。
func GetJSON(ctx context.Context, u string, out any) error {
	b, err := Get(ctx, u)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// PostJSON 发送 JSON 并解析 JSON 响应。
func PostJSON(ctx context.Context, u string, header map[string]string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := Client.Do(req)
	if err != nil {
		return Friendly(req.URL.Host, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == 429 || resp.StatusCode == 503 {
		return statusError(resp)
	}
	if resp.StatusCode/100 != 2 {
		msg := string(body)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("%s 返回 HTTP %d：%s", req.URL.Host, resp.StatusCode, msg)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

// DialContext 给 Telegram 这类 TCP 连接用，支持 socks5 和 http 代理。
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 12 * time.Second}
	p := proxyNow()
	if p == nil {
		return d.DialContext(ctx, network, addr)
	}
	if strings.HasPrefix(p.Scheme, "socks5") {
		var auth *proxy.Auth
		if p.User != nil {
			pw, _ := p.User.Password()
			auth = &proxy.Auth{User: p.User.Username(), Password: pw}
		}
		s, err := proxy.SOCKS5("tcp", p.Host, auth, d)
		if err != nil {
			return nil, err
		}
		return s.(proxy.ContextDialer).DialContext(ctx, network, addr)
	}
	conn, err := d.DialContext(ctx, "tcp", p.Host)
	if err != nil {
		return nil, err
	}
	req := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	if p.User != nil {
		pw, _ := p.User.Password()
		req += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(p.User.Username()+":"+pw)) + "\r\n"
	}
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := conn.Write([]byte(req + "\r\n")); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != 200 {
		conn.Close()
		return nil, fmt.Errorf("代理拒绝连接 %s：HTTP %d", addr, resp.StatusCode)
	}
	conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufConn{conn, br}, nil
	}
	return conn, nil
}

type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// Package qbit 通过 WebAPI 指挥 qBittorrent，兼容 4.4 到 5.x。
package qbit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrAuth 表示用户名、密码或 API Key 不对。
var ErrAuth = errors.New("qBittorrent 用户名或密码不正确")

// Client 是 WebAPI 客户端。
type Client struct {
	base, user, pass, key string
	http                  *http.Client
	mu                    sync.Mutex
	logged                bool
}

// New 创建客户端。key 不为空时用 API Key（5.2 起支持），否则用用户名密码。
func New(base, user, pass, key string) *Client {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base != "" && !strings.Contains(base, "://") {
		base = "http://" + base
	}
	jar, _ := cookiejar.New(nil)
	// 直连本机 / 局域网，不走代理。
	return &Client{base: base, user: user, pass: pass, key: key,
		http: &http.Client{Jar: jar, Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: nil, IdleConnTimeout: 30 * time.Second}}}
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, ctype string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/v2/"+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Referer", c.base)
	req.Header.Set("Origin", c.base)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("连不上 qBittorrent（%s）：请确认它正在运行，并已在“工具 → 选项 → Web UI”里启用", c.base)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return resp.StatusCode, b, err
}

func (c *Client) login(ctx context.Context) error {
	if c.key != "" {
		return nil
	}
	v := url.Values{"username": {c.user}, "password": {c.pass}}
	code, b, err := c.do(ctx, "POST", "auth/login", strings.NewReader(v.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return err
	}
	if code == 403 {
		return errors.New("qBittorrent 因多次登录失败暂时拒绝了连接，请稍后再试")
	}
	if code/100 != 2 || strings.TrimSpace(string(b)) == "Fails." {
		return ErrAuth
	}
	return nil
}

func (c *Client) call(ctx context.Context, method, path string, form url.Values, build func() (io.Reader, string)) ([]byte, error) {
	if c.base == "" {
		return nil, errors.New("还没有设置 qBittorrent 地址")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for try := 0; ; try++ {
		if !c.logged {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
			c.logged = true
		}
		var body io.Reader
		ctype, p := "", path
		switch {
		case build != nil:
			body, ctype = build()
		case method == "GET" && len(form) > 0:
			p += "?" + form.Encode()
		case method == "POST":
			body, ctype = strings.NewReader(form.Encode()), "application/x-www-form-urlencoded"
		}
		code, b, err := c.do(ctx, method, p, body, ctype)
		if err != nil {
			c.logged = false
			return nil, err
		}
		if (code == 403 || code == 401) && try == 0 {
			c.logged = false // 会话过期，重新登录一次
			continue
		}
		if code == 403 || code == 401 {
			return nil, ErrAuth
		}
		if code/100 != 2 {
			return nil, &APIError{path, code, strings.TrimSpace(string(b))}
		}
		return b, nil
	}
}

// APIError 是接口返回的错误。
type APIError struct {
	Path string
	Code int
	Msg  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("qBittorrent 接口 %s 返回 %d %s", e.Path, e.Code, e.Msg)
}

// Version 返回版本号，也用来测试连接。
func (c *Client) Version(ctx context.Context) (string, error) {
	b, err := c.call(ctx, "GET", "app/version", nil, nil)
	return strings.TrimSpace(string(b)), err
}

// DefaultSavePath 返回 qBittorrent 的默认保存目录。
func (c *Client) DefaultSavePath(ctx context.Context) (string, error) {
	b, err := c.call(ctx, "GET", "app/defaultSavePath", nil, nil)
	return strings.TrimSpace(string(b)), err
}

// AddOptions 是添加任务的参数。
type AddOptions struct {
	SavePath, Category string
	Tags               []string
	Ratio              float64 // <0 不限制
	SeedMinutes        int     // <0 不限制
	StopAtMetadata     bool    // 拿到文件列表后先停下，用于从合集里挑文件
}

func limit[T int | float64](v T) T {
	if v < 0 {
		return -1
	}
	return v
}

// Add 用磁力链接添加任务；torrent 不为空时上传 .torrent 内容。
func (c *Client) Add(ctx context.Context, magnet string, torrent []byte, o AddOptions) error {
	b, err := c.call(ctx, "POST", "torrents/add", nil, func() (io.Reader, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		f := func(k, v string) { _ = w.WriteField(k, v) }
		if torrent != nil {
			p, _ := w.CreateFormFile("torrents", "a.torrent")
			_, _ = p.Write(torrent)
		} else {
			f("urls", magnet)
		}
		f("savepath", o.SavePath)
		f("autoTMM", "false")
		f("category", o.Category)
		f("tags", strings.Join(o.Tags, ","))
		f("contentLayout", "NoSubfolder")
		// 上传 .torrent 时元数据已经齐了，stopCondition 不起作用，直接以停止状态添加。
		stop := strconv.FormatBool(o.StopAtMetadata && torrent != nil)
		f("paused", stop)  // 4.x
		f("stopped", stop) // 5.x
		f("ratioLimit", strconv.FormatFloat(limit(o.Ratio), 'f', -1, 64))
		f("seedingTimeLimit", strconv.Itoa(limit(o.SeedMinutes)))
		if o.StopAtMetadata {
			f("stopCondition", "MetadataReceived")
		}
		_ = w.Close()
		return &buf, w.FormDataContentType()
	})
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(b)) == "Fails." {
		return errors.New("qBittorrent 没有接受这个任务")
	}
	return nil
}

// Torrent 是一个任务。
type Torrent struct {
	Hash     string  `json:"hash"`
	Name     string  `json:"name"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"`
	SavePath string  `json:"save_path"`
	Size     int64   `json:"size"`
	DLSpeed  int64   `json:"dlspeed"`
	UPSpeed  int64   `json:"upspeed"`
	Ratio    float64 `json:"ratio"`
	ETA      int64   `json:"eta"`
	Seeds    int     `json:"num_seeds"`
	SeedSec  int64   `json:"seeding_time"`
	Tags     string  `json:"tags"`
}

// Done 表示文件已下载完。
func (t Torrent) Done() bool {
	return t.Progress >= 1 && t.State != "checkingUP" && t.State != "moving"
}

// Failed 表示任务出错。
func (t Torrent) Failed() bool { return t.State == "error" || t.State == "missingFiles" }

// List 按标签列出任务，返回以哈希为键的表。
func (c *Client) List(ctx context.Context, tag string) (map[string]Torrent, error) {
	b, err := c.call(ctx, "GET", "torrents/info", url.Values{"tag": {tag}}, nil)
	if err != nil {
		return nil, err
	}
	return decodeList(b)
}

// All 列出 qBittorrent 里的全部任务，包括用户自己加的。
func (c *Client) All(ctx context.Context) (map[string]Torrent, error) {
	b, err := c.call(ctx, "GET", "torrents/info", nil, nil)
	if err != nil {
		return nil, err
	}
	return decodeList(b)
}

// Get 查一个任务，不存在时 ok 为 false。
func (c *Client) Get(ctx context.Context, hash string) (Torrent, bool, error) {
	b, err := c.call(ctx, "GET", "torrents/info", url.Values{"hashes": {hash}}, nil)
	if err != nil {
		return Torrent{}, false, err
	}
	m, err := decodeList(b)
	t, ok := m[hash]
	return t, ok, err
}

func decodeList(b []byte) (map[string]Torrent, error) {
	var l []Torrent
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	m := make(map[string]Torrent, len(l))
	for _, t := range l {
		m[strings.ToLower(t.Hash)] = t
	}
	return m, nil
}

// File 是任务里的一个文件。
type File struct {
	Index    int     `json:"index"`
	Name     string  `json:"name"` // 相对保存目录的路径
	Size     int64   `json:"size"`
	Progress float64 `json:"progress"`
	Priority int     `json:"priority"`
}

// Files 列出文件；磁力链接还没拿到元数据时返回空。
func (c *Client) Files(ctx context.Context, hash string) ([]File, error) {
	b, err := c.call(ctx, "GET", "torrents/files", url.Values{"hash": {hash}}, nil)
	if err != nil {
		return nil, err
	}
	var l []File
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	for i := range l {
		if l[i].Index == 0 {
			l[i].Index = i
		}
	}
	return l, nil
}

// RenameFile 改名，qBittorrent 会继续用新名字做种。
func (c *Client) RenameFile(ctx context.Context, hash, oldPath, newPath string) error {
	_, err := c.call(ctx, "POST", "torrents/renameFile", url.Values{"hash": {hash}, "oldPath": {oldPath}, "newPath": {newPath}}, nil)
	return err
}

// SetFilePriority 设置文件优先级，0 为不下载。
func (c *Client) SetFilePriority(ctx context.Context, hash string, ids []int, prio int) error {
	if len(ids) == 0 {
		return nil
	}
	var s []string
	for _, i := range ids {
		s = append(s, strconv.Itoa(i))
	}
	_, err := c.call(ctx, "POST", "torrents/filePrio", url.Values{"hash": {hash}, "id": {strings.Join(s, "|")}, "priority": {strconv.Itoa(prio)}}, nil)
	return err
}

// Start 开始任务（5.x 叫 start，4.x 叫 resume）。
func (c *Client) Start(ctx context.Context, hash string) error {
	v := url.Values{"hashes": {hash}}
	_, err := c.call(ctx, "POST", "torrents/start", v, nil)
	var ae *APIError
	if errors.As(err, &ae) && ae.Code == 404 {
		_, err = c.call(ctx, "POST", "torrents/resume", v, nil)
	}
	return err
}

// SetLocation 把任务（连同文件）移到另一个文件夹。
func (c *Client) SetLocation(ctx context.Context, hash, dir string) error {
	_, err := c.call(ctx, "POST", "torrents/setLocation", url.Values{"hashes": {hash}, "location": {dir}}, nil)
	return err
}

// Delete 删除任务。
func (c *Client) Delete(ctx context.Context, hash string, files bool) error {
	_, err := c.call(ctx, "POST", "torrents/delete", url.Values{"hashes": {hash}, "deleteFiles": {strconv.FormatBool(files)}}, nil)
	return err
}

// AddTags 给任务加标签。
func (c *Client) AddTags(ctx context.Context, hash string, tags ...string) error {
	_, err := c.call(ctx, "POST", "torrents/addTags", url.Values{"hashes": {hash}, "tags": {strings.Join(tags, ",")}}, nil)
	return err
}

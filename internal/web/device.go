package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
)

// DiscoverPort 是局域网自动发现用的 UDP 端口，固定不变，这样管理端口改了也能找到。
const DiscoverPort = 8686

const discoverAsk = "AY-ANIME?1"

// Device 是配对过的一台连接端。只保存令牌的哈希。
type Device struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Hash  string    `json:"hash,omitempty"`
	Added time.Time `json:"added"`
	Last  time.Time `json:"last"`
	IP    string    `json:"ip"`
}

type devices struct {
	mu    sync.Mutex
	path  string
	Host  string    `json:"host"` // 本机编号，连接端靠它认出主端，换了地址也能找回来
	List  []*Device `json:"list"`
	code  string
	until time.Time
	wrong int
	saved time.Time
}

func newDevices(dir string) *devices {
	d := &devices{path: filepath.Join(dir, "devices.json")}
	if b, err := os.ReadFile(d.path); err == nil {
		_ = json.Unmarshal(b, d)
	}
	if d.Host == "" {
		d.Host = token()[:16]
		d.save()
	}
	return d
}

func (d *devices) save() {
	b, _ := json.Marshal(d)
	if err := config.WriteFile(d.path, b); err != nil {
		log.Printf("保存设备列表失败：%v", err)
	}
	d.saved = time.Now()
}

// newCode 生成配对码：6 位数字，10 分钟内有效，只能用一次，输错 5 次作废。
func (d *devices) newCode() (string, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.code != "" && time.Until(d.until) > 5*time.Minute {
		return d.code, d.until
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	d.code, d.until, d.wrong = fmt.Sprintf("%06d", n), time.Now().Add(10*time.Minute), 0
	return d.code, d.until
}

func (d *devices) redeem(code string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.code == "" || time.Now().After(d.until) {
		return errors.New("配对码已过期，请在主端重新生成一个")
	}
	if subtle.ConstantTimeCompare([]byte(code), []byte(d.code)) != 1 {
		if d.wrong++; d.wrong >= 5 {
			d.code = ""
			return errors.New("输错次数太多，这个配对码已作废，请在主端重新生成")
		}
		return errors.New("配对码不对")
	}
	d.code = ""
	return nil
}

func (d *devices) add(name, ip string) (*Device, string) {
	t := token()
	if name = strings.TrimSpace(name); name == "" {
		name = "未命名的电脑"
	}
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	now := time.Now()
	x := &Device{ID: token()[:12], Name: name, Hash: hashed(t), Added: now, Last: now, IP: ip}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.List = append(d.List, x)
	d.save()
	return x, t
}

func (d *devices) find(t, ip string) *Device {
	h := hashed(t)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, x := range d.List {
		if subtle.ConstantTimeCompare([]byte(x.Hash), []byte(h)) == 1 {
			x.Last, x.IP = time.Now(), ip
			if time.Since(d.saved) > time.Hour {
				d.save()
			}
			return x
		}
	}
	return nil
}

func (d *devices) remove(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, x := range d.List {
		if x.ID == id {
			d.List = append(d.List[:i], d.List[i+1:]...)
			d.save()
			return
		}
	}
}

func (d *devices) all(me string) []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	l := append([]*Device(nil), d.List...)
	sort.Slice(l, func(a, b int) bool { return l[a].Last.After(l[b].Last) })
	out := []map[string]any{}
	for _, x := range l {
		out = append(out, map[string]any{"id": x.ID, "name": x.Name, "added": x.Added, "last": x.Last, "ip": x.IP, "me": x.Hash == hashed(me)})
	}
	return out
}

func bearer(r *http.Request) string {
	t, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return t
}

// writeLocal 把端口和本机密钥写到数据文件夹，同一个 Windows 账号下的界面程序靠它连上来。
func (s *Server) writeLocal() {
	b, _ := json.Marshal(map[string]any{"port": s.port, "key": s.local, "pid": os.Getpid(), "version": s.Version})
	p := filepath.Join(s.dir, "core.json")
	if err := config.WriteFile(p, b); err != nil {
		log.Printf("写入 %s 失败：%v", p, err)
	}
	_ = os.Chmod(p, 0o600)
}

func private(ip net.IP) bool {
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

// announce 回答局域网里“谁是主端”的询问。只回答内网地址。
func (s *Server) announce(on bool) {
	if s.udp != nil && !on {
		_ = s.udp.Close()
		s.udp = nil
	}
	if !on || s.udp != nil {
		return
	}
	c, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", s.UDPPort))
	if err != nil {
		log.Printf("局域网自动发现不可用，仍可手动填写地址：%v", err)
		return
	}
	s.udp = c
	go func() {
		b := make([]byte, 512)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(200 * time.Millisecond) // Windows 上对方端口已关闭也会报错，继续等下一个
				continue
			}
			a, ok := from.(*net.UDPAddr)
			if !ok || !private(a.IP) || string(b[:n]) != discoverAsk {
				continue
			}
			s.mu.Lock()
			port := s.port
			s.mu.Unlock()
			out, _ := json.Marshal(map[string]any{"app": "ay-anime", "id": s.dev.Host, "name": hostname(), "port": port, "version": s.Version})
			_, _ = c.WriteTo(out, from)
		}
	}()
}

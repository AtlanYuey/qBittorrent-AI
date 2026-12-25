package engine

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/qbit"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
)

// 端到端测试：两个真实的 qBittorrent（A 下载、B 做种）+ ffmpeg 生成的视频。
// QB_A、QB_B 是地址，QB_PORT_B 是 B 的 BT 端口。
type fakeTG struct {
	mu    sync.Mutex
	files map[string]string
	sent  []string
}

func (f *fakeTG) Ready() bool { return true }
func (f *fakeTG) Search(context.Context, []string, []string, time.Time) ([]tg.File, error) {
	return nil, nil
}
func (f *fakeTG) Find(_ context.Context, _ []string, w tg.Want, _ []string, _ time.Time, src string) ([]tg.File, error) {
	var l []tg.File
	for n := range f.files {
		if p := tg.ParseName(n); w.Match(p) {
			l = append(l, tg.File{Name: n, Parsed: p})
		}
	}
	tg.SortFiles(l, src)
	return l, nil
}
func (f *fakeTG) Download(_ context.Context, x tg.File) ([]byte, error) {
	return []byte(f.files[x.Name]), nil
}
func (f *fakeTG) SendSelf(_ context.Context, s string) error {
	f.mu.Lock()
	f.sent = append(f.sent, s)
	f.mu.Unlock()
	return nil
}

func benc(v any) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%d:%s", len(x), x)
	case int:
		return fmt.Sprintf("i%de", x)
	case []any:
		s := "l"
		for _, y := range x {
			s += benc(y)
		}
		return s + "e"
	}
	panic("benc")
}

// torrent 生成种子。files 为多个时是合集。
func torrent(announce, name string, files map[string][]byte, order []string) ([]byte, string) {
	var all []byte
	list := []any{}
	for _, f := range order {
		all = append(all, files[f]...)
	}
	const piece = 16384
	var ps strings.Builder
	for i := 0; i < len(all); i += piece {
		h := sha1.Sum(all[i:min(i+piece, len(all))])
		ps.Write(h[:])
	}
	info := "d"
	if len(order) == 1 {
		info += benc("length") + benc(len(all))
	} else {
		info += benc("files") + "l"
		for _, f := range order {
			info += "d" + benc("length") + benc(len(files[f])) + benc("path") + benc([]any{f}) + "e"
		}
		info += "e"
	}
	_ = list
	info += benc("name") + benc(name) + benc("piece length") + benc(piece) + benc("pieces") + benc(ps.String()) + "e"
	h := sha1.Sum([]byte(info))
	return []byte("d" + benc("announce") + benc(announce) + "4:info" + info + "e"), hex.EncodeToString(h[:])
}

func subs(lang string, shift time.Duration) string {
	b := "[Script Info]\nPlayResX: 640\nPlayResY: 360\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,Arial,20,&H00FFFFFF,&H0000FFFF,&H00000000,&H7F404040,0,0,0,0,100,100,0,0,1,2,1,2,20,20,18,0\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
	text := map[string]string{"chs": "这次我一定要把钱赢回来", "cht": "這次我一定要把錢贏回來", "eng": "I will win it back this time"}[lang]
	at := 2 * time.Second
	for i := 0; i < 60; i++ {
		at += time.Duration(700+(i*i*137)%1900) * time.Millisecond
		f := func(d time.Duration) string {
			d += shift
			return fmt.Sprintf("0:%02d:%05.2f", int(d.Minutes()), (d % time.Minute).Seconds())
		}
		b += fmt.Sprintf("Dialogue: 0,%s,%s,Default,,0,0,0,,%s%d\n", f(at), f(at+600*time.Millisecond), text, i)
	}
	return b
}

func video(t *testing.T, dir, name string, tracks ...string) []byte {
	args := []string{"-y", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=160x90:d=130:r=5"}
	maps := []string{"-map", "0"}
	for i, l := range tracks {
		p := filepath.Join(dir, fmt.Sprintf("%s-%d.ass", name, i))
		os.WriteFile(p, []byte(subs(l, 0)), 0o644)
		args = append(args, "-i", p)
		maps = append(maps, "-map", fmt.Sprint(i+1), fmt.Sprintf("-metadata:s:s:%d", i), "title="+l)
	}
	out := filepath.Join(dir, name+".mkv")
	args = append(append(args, maps...), "-c:v", "libx264", "-preset", "ultrafast", "-c:s", "ass", "-metadata", "title="+name, out)
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	b, _ := os.ReadFile(out)
	return b
}

// login 返回已登录的客户端，用来调用产品代码不需要的接口。
func login(base string) *http.Client {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	if r, err := c.PostForm(base+"/api/v2/auth/login", url.Values{"username": {"admin"}, "password": {"testpass"}}); err == nil {
		r.Body.Close()
	}
	return c
}

// localPeers 是做种端在本机上的所有地址。
func localPeers(port int) []string {
	out := []string{fmt.Sprintf("127.0.0.1:%d", port)}
	l, _ := net.InterfaceAddrs()
	for _, a := range l {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			out = append(out, fmt.Sprintf("%s:%d", n.IP, port))
		}
	}
	return out
}

// dumpQB 在测试失败时输出 qBittorrent 自己的说法。
func dumpQB(t *testing.T, name, base, hash string) {
	c := login(base)
	for _, p := range []string{"torrents/trackers?hash=" + hash, "sync/torrentPeers?hash=" + hash, "log/peers", "log/main", "app/preferences"} {
		r, err := c.Get(base + "/api/v2/" + p)
		if err != nil {
			t.Log(name, err)
			continue
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		t.Logf("%s %s\n%s", name, p, b[max(0, len(b)-3500):])
	}
}

func TestEndToEnd(t *testing.T) {
	if os.Getenv("QB_A") == "" {
		t.Skip("没有设置 QB_A / QB_B")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	work, seedDir, root := t.TempDir(), t.TempDir(), t.TempDir()

	// 小 tracker：把 B 告诉 A。
	var bPort int
	fmt.Sscan(os.Getenv("QB_PORT_B"), &bPort)
	mux := http.NewServeMux()
	var announced sync.Map
	mux.HandleFunc("/announce", func(w http.ResponseWriter, r *http.Request) {
		announced.Store(r.URL.Query().Get("port")+" "+hex.EncodeToString([]byte(r.URL.Query().Get("info_hash")))[:6], r.UserAgent())
		peers := string([]byte{127, 0, 0, 1, byte(bPort >> 8), byte(bPort)})
		if r.URL.Query().Get("port") == fmt.Sprint(bPort) {
			peers = "" // 不能把 B 自己的地址告诉 B：它连到自己后会封掉这个 IP，A 就连不进来了
		}
		fmt.Fprintf(w, "d8:intervali5e5:peers%d:%se", len(peers), peers)
	})
	var torrents sync.Map
	mux.HandleFunc("/t/", func(w http.ResponseWriter, r *http.Request) {
		if b, ok := torrents.Load(strings.TrimPrefix(r.URL.Path, "/t/")); ok {
			w.Write(b.([]byte))
			return
		}
		http.NotFound(w, r)
	})
	// Bangumi 替身。
	mux.HandleFunc("/v0/search/subjects", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":622288,"type":2,"name":"FX戦士くるみちゃん","name_cn":"FX战士久留美","date":"2026-10-01","eps":4,"total_episodes":4}]}`)
	})
	mux.HandleFunc("/v0/subjects/622288", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":622288,"type":2,"name":"FX戦士くるみちゃん","name_cn":"FX战士久留美","date":"2026-10-01","eps":4,"total_episodes":4}`)
	})
	mux.HandleFunc("/v0/episodes", func(w http.ResponseWriter, r *http.Request) {
		var l []map[string]any
		for i := 1; i <= 4; i++ {
			l = append(l, map[string]any{"ep": i, "sort": i, "name_cn": fmt.Sprint("第", i), "airdate": time.Date(2026, 10, 1+7*(i-1), 0, 0, 0, 0, time.UTC).Format("2006-01-02")})
		}
		json.NewEncoder(w).Encode(map[string]any{"total": 4, "data": l})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	bangumi.SetBase(srv.URL)

	a, b := qbit.New(os.Getenv("QB_A"), "admin", "testpass", ""), qbit.New(os.Getenv("QB_B"), "admin", "testpass", "")
	var items []source.Item
	var mu sync.Mutex
	var hashes []string
	release := func(title string, at time.Time, files map[string][]byte, order ...string) string {
		name := strings.ReplaceAll(title, " / ", "_")
		if len(order) == 1 {
			name = order[0]
		}
		body, h := torrent(srv.URL+"/announce", name, files, order)
		dir := filepath.Join(seedDir, h)
		base := dir
		os.MkdirAll(base, 0o755)
		for _, f := range order {
			os.WriteFile(filepath.Join(base, f), files[f], 0o644)
		}
		_ = b.Delete(ctx, h, false)
		_ = a.Delete(ctx, h, false)
		o := qbit.AddOptions{SavePath: base, Tags: []string{"seed"}, Ratio: -1, SeedMinutes: -1}
		if err := b.Add(ctx, "", body, o); err != nil {
			t.Fatal(err)
		}
		for i := 0; ; i++ { // 等做种端校验完
			if x, _, _ := b.Get(ctx, h); x.Done() {
				break
			} else if i > 50 {
				t.Fatalf("做种端没有就绪：%+v", x)
			}
			time.Sleep(100 * time.Millisecond)
		}
		torrents.Store(h, body)
		mu.Lock()
		items = append(items, source.Item{Hash: h, Title: title, Torrent: srv.URL + "/t/" + h, Magnet: "magnet:?xt=urn:btih:" + h + "&tr=" + url.QueryEscape(srv.URL+"/announce"), Published: at})
		hashes = append(hashes, h)
		mu.Unlock()
		return h
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, h := range hashes {
			_ = a.Delete(c, h, true)
			_ = b.Delete(c, h, true)
		}
	}()

	d := func(m time.Month, day, h int) time.Time { return time.Date(2026, m, day, h, 0, 0, 0, time.UTC) }
	nix := func(n int) string {
		return fmt.Sprintf("[Nix-Raws] FX战士久留美 / FX Senshi Kurumi-chan S01E%02d [CR WEB-DL 1080p AVC AAC][简繁内封]", n)
	}
	one := func(tr ...string) (map[string][]byte, string) {
		n := fmt.Sprintf("v%d.mkv", time.Now().UnixNano())
		return map[string][]byte{n: video(t, work, strings.TrimSuffix(n, ".mkv"), tr...)}, n
	}
	f1, n1 := one("eng", "cht", "chs")
	f2, n2 := one("eng", "cht")
	f3, n3 := one("eng")
	release(nix(1), d(10, 1, 12), f1, n1)
	release(nix(2), d(10, 8, 12), f2, n2)
	// 第 3 集主源缺失，只有没有中文字幕的 CR 源；第 4 集只在合集里。
	h3 := release("[SubsPlease] FX Senshi Kurumi-chan - 03 (1080p CR) [AAAA].mkv", d(10, 15, 12), f3, n3)
	f3c, n3c := one("eng")
	release("[Erai-raws] FX战士久留美 / FX Senshi Kurumi-chan - 01 [1080p CR WEB-DL AVC AAC]", d(10, 1, 13), f3c, n3c) // 第二个组，用来学罗马音
	batch := map[string][]byte{}
	var border []string
	for i := 1; i <= 4; i++ {
		f, n := one("chs")
		nn := fmt.Sprintf("[XYZ] FX Senshi Kurumi-chan - %02d [1080p].mkv", i)
		batch[nn] = f[n]
		border = append(border, nn)
	}
	release("[XYZ] FX战士久留美 / FX Senshi Kurumi-chan [01-04 合集][1080p][简体内封]", d(10, 25, 12), batch, border...)

	cfg, _ := config.Open(t.TempDir())
	c := cfg.Get()
	c.Root = root
	c.QB.URL, c.QB.User, c.QB.Pass = os.Getenv("QB_A"), "admin", "testpass"
	c.Notify.Telegram = true
	if err := cfg.Set(c); err != nil {
		t.Fatal(err)
	}
	ft := &fakeTG{files: map[string]string{
		"CHS_FX戰士久留美 03_Viu.ass": subs("cht", -7*time.Second),
		"CHS_FX戰士久留美 02_Viu.ass": subs("chs", 0),
		"CHS_另一部動畫 03_Viu.ass":   subs("chs", 0),
	}}
	e, err := New(t.TempDir(), cfg, ft)
	if err != nil {
		t.Fatal(err)
	}
	now := d(10, 26, 12)
	e.now = func() time.Time { return now }
	e.Fetch = func(context.Context, source.Query, func(string) bool) ([]source.Item, map[string]error) {
		mu.Lock()
		defer mu.Unlock()
		out := append([]source.Item(nil), items...)
		for i := range out {
			out[i].Info = parseInfo(out[i].Title)
		}
		return out, nil
	}

	mid, err := e.Chat.Send("我要追《FX 战士久留美》", nil)
	if err != nil {
		t.Fatal(err)
	}
	r := waitChat(t, e.Chat, mid)
	if len(r.Found) != 1 || r.Found[0].State != FoundAdded {
		t.Fatalf("%+v", r)
	}
	id := r.Found[0].Show
	peer := login("http://" + os.Getenv("QB_A"))
	settle := func(want int) *Show {
		for i := 0; i < 60; i++ {
			e.Check(ctx, id)
			e.Monitor(ctx)
			// 直接告诉 A 做种端在哪，不等它去问 tracker。
			if r, err := peer.PostForm("http://"+os.Getenv("QB_A")+"/api/v2/torrents/addPeers", url.Values{"hashes": {strings.Join(hashes, "|")}, "peers": {localPeers(bPort)[0]}}); err == nil {
				r.Body.Close()
			}
			sh := e.Show(id)
			n := 0
			for _, x := range sh.Eps {
				if x.State == EpDone && x.Old == nil {
					n++
				}
			}
			if n >= want {
				return sh
			}
			time.Sleep(400 * time.Millisecond)
		}
		for _, x := range e.Show(id).Sorted() {
			l, _ := e.LiveOf(x.Hash)
			t.Logf("%v %s %s %+v", x.N, x.State, x.Note, l)
		}
		for _, ev := range e.Events(50) {
			t.Log(ev.Level, ev.Text)
		}
		announced.Range(func(k, v any) bool { t.Log("向 tracker 汇报：", k, v); return true })
		for name, addr := range map[string]string{"A": os.Getenv("QB_A"), "B": os.Getenv("QB_B")} {
			dumpQB(t, name, "http://"+addr, e.Show(id).Sorted()[0].Hash)
		}
		for _, p := range localPeers(bPort) {
			c, err := net.DialTimeout("tcp", p, 2*time.Second)
			t.Log("直接连接", p, err)
			if err == nil {
				c.Close()
			}
		}
		if b, err := exec.Command("netstat", "-an").Output(); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if strings.Contains(l, "2688") {
					t.Log(strings.TrimSpace(l))
				}
			}
		}
		t.Fatal("没有在限定时间内完成")
		return nil
	}
	sh := settle(4)
	if sh.Primary == nil || sh.Primary.Group != "Nix-Raws" {
		t.Errorf("主源：%+v", sh.Primary)
	}
	dir := filepath.Join(root, "2026-10", "FX 战士久留美")
	check := func(n int, state string, words ...string) {
		t.Helper()
		x := sh.Eps[fmt.Sprint(n)]
		base := filepath.Join(dir, fmt.Sprintf("FX 战士久留美 S01E%02d", n))
		if x.Video != base+".mkv" || !exists(x.Video) {
			t.Errorf("第 %d 集视频：%s", n, x.Video)
		}
		b, err := os.ReadFile(base + ".ass")
		if err != nil || x.Sub.State != state {
			t.Errorf("第 %d 集字幕：%v %+v", n, err, x.Sub)
			return
		}
		for _, w := range append(words, "Style: Default,AtlanYuey Sans R SC SemiBold,185,", "PlayResY: 2160", "这次我一定要把钱赢回来") {
			if !strings.Contains(string(b), w) {
				t.Errorf("第 %d 集字幕缺少 %q", n, w)
			}
		}
		t.Logf("第 %d 集：%s | %s | %s", n, x.Title, x.Sub.State, x.Sub.Detail)
	}
	first := "Dialogue: 0,0:00:02.70,"
	check(1, SubEmbedded, first)
	check(2, SubEmbedded, first)
	check(3, SubTelegram, first) // 字幕早了 7 秒，应自动对准
	check(4, SubEmbedded, first)
	if !sh.Eps["3"].Fallback || !sh.Eps["4"].Batch {
		t.Error("第 3 集应为备用源，第 4 集应来自合集")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 8 {
		var l []string
		for _, x := range entries {
			l = append(l, x.Name())
		}
		t.Logf("文件夹内容：%q", l)
	}

	// 合集只应下载第 4 集那一个文件。
	bf, _ := a.Files(ctx, sh.Eps["4"].Hash)
	for _, f := range bf {
		if got := strings.Contains(f.Name, "E04"); got != (f.Priority > 0) {
			t.Errorf("合集文件勾选不对：%+v", f)
		}
	}

	// 主源补发第 3 集：应自动替换，旧任务和旧文件消失。
	f3b, n3b := one("chs")
	nh := release(nix(3), d(10, 26, 11), f3b, n3b)
	e.Check(ctx, id)
	sh = settle(4)
	if x := sh.Eps["3"]; x.Hash != nh || x.Fallback {
		t.Errorf("没有换回主源：%+v", x)
	}
	check(3, SubEmbedded, first)
	if _, ok, _ := a.Get(ctx, h3); ok {
		t.Error("旧任务应已删除")
	}

	// 手动平移、上传。
	if err := e.ShiftSub(id, 1, 1500); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(sh.Eps["1"].Sub.File); !strings.Contains(string(b), "Dialogue: 0,0:00:04.20,") {
		t.Error("平移没有生效")
	}
	if err := e.UploadSub(id, 1, "x.srt", []byte("1\n00:00:01,000 --> 00:00:02,000\n你好\n")); err != nil {
		t.Error(err)
	}
	if n, err := e.Restyle(); n != 4 || err != nil {
		t.Error("重新套用样式：", n, err)
	}
	// 用户在 qBittorrent 里删掉任务（不删文件）后，已完成的集不受影响。
	_ = a.Delete(ctx, sh.Eps["2"].Hash, false)
	e.Monitor(ctx)
	if s := e.Show(id).Eps["2"].State; s != EpDone {
		t.Error("已完成的集不应受影响：", s)
	}
	// 重启后状态还在。
	if err := e.Remove(ctx, id, true); err != nil {
		t.Error(err)
	}
	if exists(sh.Eps["1"].Sub.File) {
		t.Error("删除时应清掉字幕")
	}
	for _, ev := range e.Events(60) {
		t.Log(ev.Level, ev.Text)
	}
}

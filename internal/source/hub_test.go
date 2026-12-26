package source

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func feed(title string, items ...string) string {
	return `<?xml version="1.0"?><rss version="2.0"><channel><title>` + title + `</title>` + strings.Join(items, "") + `</channel></rss>`
}

func entry(title, hash, extra string) string {
	return fmt.Sprintf(`<item><title><![CDATA[%s]]></title><enclosure url="magnet:?xt=urn:btih:%s" length="1"/><pubDate>Sat, 26 Dec 2026 09:00:00 +0800</pubDate>%s</item>`, title, hash, extra)
}

func TestHub(t *testing.T) {
	h1, h2 := strings.Repeat("a", 40), strings.Repeat("b", 40)
	torrent := "d8:announce3:foo4:infod6:lengthi5e4:name5:a.mkvee"
	sum := sha1.Sum([]byte("d6:lengthi5e4:name5:a.mkve"))
	h3 := hex.EncodeToString(sum[:])
	var busy atomic.Bool
	var hits, busyHits atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/a.xml", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Query().Get("q") != "" {
			fmt.Fprint(w, feed("甲", entry("[ANi] 番 - 01 [1080P][Baha]", h2, "")))
			return
		}
		fmt.Fprint(w, feed("甲", entry("[黒ネズミたち] 番 - 02 (CR 1920x1080 AVC AAC MKV)", h1, "")))
	})
	mux.HandleFunc("/b.xml", func(w http.ResponseWriter, r *http.Request) {
		if busy.Load() {
			busyHits.Add(1)
			w.Header().Set("Retry-After", "1800")
			w.WriteHeader(429)
			return
		}
		// 同一个种子，这边知道大小；还有一条只给了种子地址。
		fmt.Fprint(w, feed("乙", entry("[黒ネズミたち] 番 - 02 (CR 1920x1080 AVC AAC MKV)", strings.ToUpper(h1), `<size>900.0 MiB</size>`),
			`<item><title>[X] 番 - 03 [1080p]</title><enclosure url="`+srv.URL+`/3.torrent" type="application/x-bittorrent"/><pubDate>Sat, 26 Dec 2026 10:00:00 +0800</pubDate></item>`,
			`<item><title>[X] 别的 - 03 [1080p]</title><enclosure url="`+srv.URL+`/4.torrent"/></item>`))
	})
	mux.HandleFunc("/3.torrent", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, torrent) })
	mux.HandleFunc("/home/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><link rel="alternate" type="application/rss+xml" title="x" href="/a.xml"></head></html>`)
	})
	a, b := Custom("甲", srv.URL+"/a.xml?q={q}"), Custom("乙", srv.URL+"/b.xml")
	h := NewHub()
	h.Gap = 0
	ctx := context.Background()
	if n := len(h.Latest(ctx, []Site{a, b})); n != 3 {
		t.Fatalf("应有 3 条新的：%d %+v", n, h.Status())
	}
	if n := len(h.Latest(ctx, []Site{a, b})); n != 0 {
		t.Fatalf("第二次没有新的：%d", n)
	}
	q := Query{Names: []string{"番"}, Age: time.Hour, Match: func(it Item) bool { return strings.Contains(it.Title, "番") }}
	l, errs := h.Find(ctx, q, []Site{a, b})
	if len(l) != 3 || len(errs) != 0 {
		t.Fatalf("%+v %v", l, errs)
	}
	got := map[string]Item{}
	for _, it := range l {
		got[it.Hash] = it
	}
	if x := got[h1]; x.Size != 900<<20 || len(x.Sites) != 2 || x.Info.Source != "CR" {
		t.Errorf("没有合并：%+v", x)
	}
	if got[h3].Title == "" {
		t.Errorf("没有从种子算出哈希：%v", got)
	}
	before := hits.Load()
	if l, _ = h.Find(ctx, q, []Site{a, b}); len(l) != 3 || hits.Load() != before {
		t.Error("一小时内不该再搜", len(l), hits.Load(), before)
	}
	if l, _ = h.Find(ctx, q, []Site{a}); len(l) != 2 {
		t.Error("关掉的站不该再用", len(l))
	}
	// 对方说太频繁：歇着，不再去打扰，已经读到的照样能用。
	busy.Store(true)
	h.Latest(ctx, []Site{a, b})
	h.Latest(ctx, []Site{a, b})
	s := h.Status()["乙"]
	if busyHits.Load() != 1 || s.Err == "" || time.Until(s.Until) < 25*time.Minute || time.Until(s.Until) > 31*time.Minute {
		t.Errorf("429 之后应按对方说的时间停下：访问了 %d 次，%+v", busyHits.Load(), s)
	}
	if l, _ = h.Find(ctx, q, []Site{a, b}); len(l) != 3 {
		t.Error("出错后以前读到的也该留着", len(l))
	}

	if s, l, err := Probe(ctx, srv.URL+"/home/"); err != nil || s.Name != "甲" || s.Latest != srv.URL+"/a.xml" || len(l) != 1 {
		t.Errorf("从首页找 RSS：%+v %d %v", s, len(l), err)
	}
	if _, _, err := Probe(ctx, "https://nyaa.si"); err == nil || !strings.Contains(err.Error(), "内置") {
		t.Error("内置的站不用再添加：", err)
	}
	if InfoHash([]byte("<html>")) != "" || InfoHash([]byte("d4:info")) != "" || InfoHash([]byte("d4:infod99999999:")) != "" {
		t.Error("坏的种子文件应返回空")
	}
}

func TestLabel(t *testing.T) {
	for u, want := range map[string]string{
		"https://nyaa.si/?page=rss&u=varyg1001": "nyaa.si · varyg1001",
		"https://acg.rip/user/5570.xml":         "acg.rip · 5570",
		"https://www.example.com/rss.xml":       "example.com",
		"https://example.com/feed/anime":        "example.com · anime",
	} {
		if got := Custom("", u).label(); got != want {
			t.Errorf("%s：%s，应为 %s", u, got, want)
		}
	}
}

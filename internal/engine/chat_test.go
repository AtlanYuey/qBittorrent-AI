package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/pic"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

func waitChat(t *testing.T, c *Chat, id int64) *Msg {
	t.Helper()
	for range 200 {
		m := c.get(id)
		busy := m.State != ChatDone && m.State != ChatError
		for _, f := range m.Found {
			busy = busy || f.State == FoundAdding || f.State == FoundSearch
		}
		if !busy {
			return m
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("对话一直没有结束")
	return nil
}

func TestParseList(t *testing.T) {
	names := func(l []Want) string {
		var s []string
		for _, w := range l {
			s = append(s, w.Title+"/"+w.Origin+"/"+w.Date+"/"+w.Season)
		}
		return strings.Join(s, ";")
	}
	cases := []struct {
		in, want string
		sure     bool
	}{
		{"```\nAY-ANIME v1\nFX 战士久留美 | FX戦士くるみちゃん | 2026-10 | 1\n葬送的芙莉莲 | 葬送のフリーレン | 2026年1月 | 第二季\n请问您今天要来点兔子吗？ | | | \nEND\n```\n还需要别的吗？", "FX 战士久留美/FX戦士くるみちゃん/2026-10/1;葬送的芙莉莲/葬送のフリーレン/2026-01/2;请问您今天要来点兔子吗？///", true},
		{"好的，图片里有这些：\n\n| 序号 | 中文名 | 原名 | 开播 | 季 |\n|---|---|---|---|---|\n| 1 | 久留美 | くるみ | 2026/10 | 1 |\n| 2 | 某剧场版 |  | 2026-12 | 剧场版 |", "久留美/くるみ/2026-10/1;某剧场版//2026-12/剧场版", true},
		{"帮我追这些：\n1. 葬送的芙莉莲\n2. 《孤独摇滚！》\n3、药屋少女的呢喃（薬屋のひとりごと）2023年10月", "葬送的芙莉莲///;孤独摇滚！///;药屋少女的呢喃/薬屋のひとりごと/2023-10/", true},
		{`{"shows":[{"title":"久留美","origin":"くるみ","date":"2026-10","season":1},"芙莉莲"]}`, "久留美/くるみ/2026-10/1;芙莉莲///", true},
		{"我要追《久留美》《芙莉莲》", "久留美///;芙莉莲///", true},
		{"葬送的芙莉莲\n孤独摇滚", "葬送的芙莉莲///;孤独摇滚///", false},
		{"我要追《久留美》", "", false},
		{"最近有哪些新番值得看", "", false},
		{"你好\n推荐一下新番", "", false},
		{"新番清单\n久留美 | くるみ | 2026-10 | 1\n芙莉莲 | | 2026-01 | 2\n以上", "久留美/くるみ/2026-10/1;芙莉莲//2026-01/2", true},
		{Template, "", true},
		{Template + "\n\nAY-ANIME v1\n久留美 | | 2026-10 |\nEND", "久留美//2026-10/", true},
	}
	for _, c := range cases {
		l, sure := ParseList(c.in)
		if got := names(l); got != c.want || (len(l) > 0 && sure != c.sure) {
			t.Errorf("%q\n得到 %q %v\n应为 %q %v", c.in, got, sure, c.want, c.sure)
		}
	}
}

func TestMatchWant(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	l := []bangumi.Subject{
		{ID: 1, NameCN: "葬送的芙莉莲", Name: "葬送のフリーレン", Date: "2023-09-29", Platform: "TV"},
		{ID: 2, NameCN: "葬送的芙莉莲 第二季", Name: "葬送のフリーレン 第2期", Date: "2026-01-16", Platform: "TV"},
		{ID: 3, NameCN: "FX战士久留美", Name: "FX戦士くるみちゃん", Date: "2026-10-01", Platform: "TV"},
	}
	for _, c := range []struct {
		w    Want
		id   int
		sure bool
	}{
		{Want{Title: "葬送的芙莉莲"}, 1, false},
		{Want{Title: "葬送的芙莉莲", Season: "1"}, 1, true},
		{Want{Title: "葬送的芙莉莲", Season: "2"}, 2, true},
		{Want{Title: "葬送的芙莉莲", Date: "2026-01"}, 2, true},
		{Want{Title: "FX 战士久留美"}, 3, true},
		{Want{Title: "外汇战士", Origin: "FX戦士くるみちゃん", Date: "2026-10", Season: "1"}, 3, true},
		{Want{Title: "完全无关的番", Date: "2020-01"}, 0, false},
	} {
		i, sure := matchWant(l, c.w, now)
		if sure != c.sure || c.id > 0 && (i < 0 || l[i].ID != c.id) {
			t.Errorf("%+v → %d %v", c.w, i, sure)
		}
	}
}

func TestTiles(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 1200, 9000))
	for y := range 9000 {
		m.Set(600, y, color.RGBA{uint8(y), 0, 0, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	full, thumb, err := pic.Normalize(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	l, err := pic.Tiles(full)
	if err != nil || len(l) < 6 || len(l) > 12 {
		t.Fatal(len(l), err)
	}
	h := 0
	for _, x := range l {
		c, _, err := image.DecodeConfig(bytes.NewReader(x))
		if err != nil || c.Height > 1570 || c.Width != 1200 {
			t.Fatal(c, err)
		}
		h += c.Height
	}
	if h < 9000 {
		t.Error("切块没有盖住整张图：", h)
	}
	if c, _, _ := image.DecodeConfig(bytes.NewReader(thumb)); c.Width < 300 {
		t.Error("长图缩略图太窄：", c)
	}
	if _, _, err := pic.Normalize([]byte("不是图片")); err == nil {
		t.Error("坏图片没有报错")
	}
}

// TestChatAI 用假的 AI 和 Bangumi 走一遍：发图认番、自由对话、注入防护。
func TestChatAI(t *testing.T) {
	subjects := []map[string]any{
		{"id": 11, "name": "FX戦士くるみちゃん", "name_cn": "FX战士久留美", "date": "2026-10-01", "platform": "TV", "eps": 12},
		{"id": 12, "name": "葬送のフリーレン", "name_cn": "葬送的芙莉莲", "date": "2023-09-29", "platform": "TV", "eps": 28},
		{"id": 13, "name": "葬送のフリーレン 第2期", "name_cn": "葬送的芙莉莲 第二季", "date": "2026-01-16", "platform": "TV", "eps": 10},
	}
	bgm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v0/search"):
			var in struct{ Keyword string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			var out []map[string]any
			for _, s := range subjects {
				if k := []rune(in.Keyword); strings.Contains(s["name_cn"].(string)+s["name"].(string), string(k[len(k)-2:])) || strings.Contains(in.Keyword, "芙莉莲") && s["id"].(int) > 11 {
					out = append(out, s)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
		case strings.HasPrefix(r.URL.Path, "/v0/subjects/"):
			for _, s := range subjects {
				if strings.HasSuffix(r.URL.Path, fmt.Sprint("/", s["id"])) {
					_ = json.NewEncoder(w).Encode(s)
				}
			}
		default:
			_, _ = io.WriteString(w, `{"total":0,"data":[]}`)
		}
	}))
	defer bgm.Close()
	bangumi.SetBase(bgm.URL)
	defer bangumi.SetBase("https://api.bgm.tv")

	answer, gotImages, strict := "", 0, false
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strict && bytes.Contains(b, []byte("response_format")) {
			http.Error(w, `{"error":{"message":"unsupported"}}`, 400)
			return
		}
		gotImages = max(gotImages, bytes.Count(b, []byte("data:image/jpeg;base64,")))
		w.Header().Set("Content-Type", "text/event-stream")
		for _, r := range answer {
			c, _ := json.Marshal(string(r))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", c)
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer ai.Close()

	dir := t.TempDir()
	cfg, _ := config.Open(dir)
	c := cfg.Get()
	c.Root = t.TempDir()
	c.AIs = []config.AI{{ID: "1", Kind: "openai", BaseURL: ai.URL, Key: "k", Model: "m", Vision: true}}
	if err := cfg.Set(c); err != nil {
		t.Fatal(err)
	}
	e, err := New(dir, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC) }
	e.Fetch = func(context.Context, source.Query, []source.Site) ([]source.Item, map[string]error) {
		return nil, nil
	}

	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 900, 2600)))
	img, err := e.Chat.PutImage(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	strict = true
	answer = `{"reply":"图里有三部。","track":false,"shows":[{"title":"FX战士久留美","origin":"FX戦士くるみちゃん","date":"2026-10","season":"1"},{"title":"葬送的芙莉莲","origin":"","date":"","season":""},{"title":"不存在的番名称","origin":"","date":"","season":""}],"actions":[{"action":"remove","title":"FX战士久留美"}]}`
	id, err := e.Chat.Send("", []string{img})
	if err != nil {
		t.Fatal(err)
	}
	m := waitChat(t, e.Chat, id)
	if gotImages != 2 {
		t.Errorf("长图应切成 2 块，实际 %d", gotImages)
	}
	if m.Text != "图里有三部。" || len(m.Found) != 3 || m.Found[0].State != FoundSure || m.Found[1].State != FoundPick || m.Found[2].State != FoundNone && m.Found[2].State != FoundPick || len(m.Asks) != 0 {
		t.Fatalf("%+v %+v %+v %+v", m, m.Found[0], m.Found[1], m.Found[2])
	}
	if len(e.Shows()) != 0 {
		t.Fatal("没有说要追就开始追了")
	}
	if err := e.Chat.Pick(id, 1, 13); err != nil {
		t.Fatal(err)
	}
	if err := e.Chat.Add(id, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	m = waitChat(t, e.Chat, id)
	if m.Found[0].State != FoundAdded || m.Found[1].State != FoundAdded || m.Found[1].Show != "b13" || len(e.Shows()) != 2 {
		t.Fatalf("%+v %+v", m.Found[0], m.Found[1])
	}

	// 一句话里既有闲聊又有操作；删除要先确认。
	strict = false
	answer = `<think>想一想</think>{"reply":"好的，\n这就处理。","actions":[{"action":"pause","title":"FX战士久留美"},{"action":"remove","title":"葬送的芙莉莲 第二季"}]}`
	id, _ = e.Chat.Send("暂停久留美，芙莉莲不看了", nil)
	m = waitChat(t, e.Chat, id)
	if m.Text != "好的，\n这就处理。" || len(m.Notes) != 1 || !strings.Contains(m.Notes[0], "已暂停") || len(m.Asks) != 1 || len(e.Shows()) != 2 {
		t.Fatalf("%+v", m)
	}
	if err := e.Chat.Confirm(context.Background(), id, 0, true, false); err != nil || len(e.Shows()) != 1 {
		t.Fatal(err, len(e.Shows()))
	}
	if e.Chat.Confirm(context.Background(), id, 0, true, false) == nil {
		t.Error("同一个问题确认了两次")
	}

	// 普通闲聊，模型没有按格式回答也要能显示。
	answer = "你好！想追什么番？"
	id, _ = e.Chat.Send("你好", nil)
	if m = waitChat(t, e.Chat, id); m.Text != answer || m.State != ChatDone {
		t.Fatalf("%+v", m)
	}

	// 第一个 AI 用不了时自动换下一个，并告诉用户；下一句直接用后面的。
	poor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "{}", 402) }))
	defer poor.Close()
	if err := cfg.Update(func(c *config.Config) {
		c.AIs = append([]config.AI{{ID: "2", Kind: "openai", BaseURL: poor.URL, Key: "k", Model: "p"}}, c.AIs...)
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		id, _ = e.Chat.Send("你好", nil)
		if m = waitChat(t, e.Chat, id); m.Text != answer || m.State != ChatDone || len(m.Notes) != 1-i || i == 0 && !strings.Contains(m.Notes[0], "账户余额不足，换成 ") {
			t.Fatalf("%+v", m)
		}
	}
	if ev := e.Events(1); len(ev) != 1 || !strings.Contains(ev[0].Text, "余额不足。请到“设置 → AI”") {
		t.Error(ev)
	}

	// 重新打开后对话还在。
	e.Chat.save()
	if e2, err := New(dir, cfg, nil); err != nil || len(e2.Chat.msgs) != 10 {
		t.Fatal(err)
	}
	ep, rev, l := e.Chat.Since(0, 0)
	if len(l) != 10 {
		t.Fatal(len(l))
	}
	if _, _, l = e.Chat.Since(ep, rev); len(l) != 0 {
		t.Error("没有变化却返回了消息")
	}
	e.Chat.Clear()
	if _, err := e.Chat.Image(img, true); err == nil {
		t.Error("清空后图片还在")
	}
}

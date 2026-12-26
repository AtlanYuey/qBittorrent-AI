package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// 一个假的服务，按模型名给出不同的反应。
func fake(t *testing.T) (func(...string) Group, func() []string) {
	var mu sync.Mutex
	var asked []string
	sv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_, m, _ := strings.Cut(string(b), `"model":"`)
		m, _, _ = strings.Cut(m, `"`)
		mu.Lock()
		asked = append(asked, m)
		mu.Unlock()
		say := func(s string) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", s)
			w.(http.Flusher).Flush()
		}
		switch m {
		case "silent": // 一直不回应
			<-r.Context().Done()
		case "stuck": // 说到一半没了
			say(`{"reply":"半句`)
			<-r.Context().Done()
		case "slow": // 说得慢，但一直在说
			for range 6 {
				say(" ")
				time.Sleep(60 * time.Millisecond)
			}
			say(`{"reply":"slow"}`)
		case "busy":
			w.Header().Set("Retry-After", "120")
			http.Error(w, "{}", 429)
		case "poor":
			http.Error(w, `{"error":{"message":"Insufficient balance"}}`, 402)
		case "badkey":
			http.Error(w, `{"error":{"message":"API key not valid. Please pass a valid API key."}}`, 400)
		case "refuse":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":""},"finish_reason":"content_filter"}]}`)
		case "chatty":
			say("不按格式回答")
		default:
			say(`{"reply":"` + m + `"}`)
		}
	}))
	t.Cleanup(func() { sv.CloseClientConnections(); sv.Close() })
	group := func(models ...string) Group {
		g := Group{Health: &Health{}, Wait: 200 * time.Millisecond}
		for _, m := range models {
			for _, k := range []string{"openai", "claude"} {
				if m2, ok := strings.CutPrefix(m, k+":"); ok {
					g.List = append(g.List, Client{ID: m, Name: m2, Kind: k, BaseURL: sv.URL, Key: "k", Model: m2, Vision: strings.Contains(m, "vl")})
				}
			}
		}
		return g
	}
	return group, func() []string { mu.Lock(); defer mu.Unlock(); l := asked; asked = nil; return l }
}

func TestFallback(t *testing.T) {
	group, asked := fake(t)
	for _, c := range []struct {
		models string
		rest   bool // 第一个要不要歇着
	}{
		{"openai:silent openai:ok", true}, {"openai:stuck openai:ok", true}, {"openai:busy openai:ok", true}, {"openai:poor openai:ok", true}, {"openai:badkey openai:ok", true},
		{"claude:silent openai:ok", true}, {"claude:busy openai:ok", true}, {"claude:badkey openai:ok", true},
		{"openai:refuse openai:ok", false}, {"openai:chatty openai:ok", false},
		{"openai:silent claude:busy openai:poor openai:ok", true},
	} {
		t.Run(c.models, func(t *testing.T) {
			t.Parallel()
			l := strings.Fields(c.models)
			g := group(l...)
			var moves []string
			g.Switch = func(a, b Client, err error) { moves = append(moves, a.Name+">"+b.Name) }
			var r struct{ Reply string }
			at := time.Now()
			if err := g.JSON(context.Background(), "s", "u", Object(map[string]any{"reply": Str}), &r); err != nil || r.Reply != "ok" {
				t.Fatal(err, r)
			}
			if d := time.Since(at); d > 3*time.Second {
				t.Error("换得太慢：", d)
			}
			if len(moves) != len(l)-1 {
				t.Error(moves)
			}
			if g.Health.Resting(l[0]) != c.rest || g.Health.Get("openai:ok").OK.IsZero() {
				t.Errorf("%+v", g.Health.m)
			}
		})
	}
	_ = asked
}

// 慢但一直有动静的不算没反应；只有一个时也不催它。
func TestSlowIsAlive(t *testing.T) {
	group, _ := fake(t)
	g := group("openai:slow", "openai:ok")
	var last string
	if s, err := g.Talk(context.Background(), "s", []Turn{{User: true, Text: "u"}}, nil, func(s string) { last = s }); err != nil || !strings.Contains(s, "slow") || last != s {
		t.Error(s, err)
	}
}

// 出过错的先歇着，直接用后面的；到时间再回头用它。
func TestRest(t *testing.T) {
	group, asked := fake(t)
	g := group("openai:busy", "openai:ok")
	now := time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)
	g.Health.now = func() time.Time { return now }
	ask := func(want ...string) {
		t.Helper()
		var r struct{ Reply string }
		if err := g.JSON(context.Background(), "s", "u", Object(map[string]any{"reply": Str}), &r); err != nil {
			t.Error(err)
		}
		if got := asked(); !slices.Equal(got, want) {
			t.Errorf("问了 %v，应为 %v", got, want)
		}
	}
	ask("busy", "ok")
	ask("ok")
	now = now.Add(121 * time.Second) // 服务说 120 秒后再来
	ask("busy", "ok")
	g.List = g.List[:1] // 只剩下歇着的，照样试
	if err := g.JSON(context.Background(), "s", "u", Object(map[string]any{"reply": Str}), &struct{}{}); err == nil || err.Error() != "busy：请求太频繁或额度用完了" {
		t.Error(err)
	}
}

func TestAllFail(t *testing.T) {
	group, asked := fake(t)
	g := group("openai:poor", "openai:badkey")
	var told []string
	g.Health.Broken = func(n, why string) { told = append(told, n) }
	for range 2 {
		_, err := g.Talk(context.Background(), "s", []Turn{{User: true, Text: "u"}}, nil, nil)
		if err == nil || err.Error() != "2 个 AI 都没成功。poor 账户余额不足；badkey 密钥无效，或者没有这个模型的权限" {
			t.Error(err)
		}
	}
	if !slices.Equal(told, []string{"poor", "badkey"}) {
		t.Error("同一个问题只该报一次：", told)
	}
	asked()
	// 用户点停止时不再往后换。
	g = group("openai:silent", "openai:ok")
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, stop)
	if _, err := g.Talk(ctx, "s", []Turn{{User: true, Text: "u"}}, nil, nil); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if got := asked(); !slices.Equal(got, []string{"silent"}) || g.Health.Resting("openai:silent") {
		t.Error(got, g.Health.m)
	}
	// 看图只找能看图的。
	if l := group("openai:ok", "openai:ok-vl").See().List; len(l) != 1 || l[0].Name != "ok-vl" {
		t.Error(l)
	}
	if (Group{}).Enabled() || (Group{}).JSON(context.Background(), "", "", nil, nil) == nil {
		t.Error("没接入时应报错")
	}
}

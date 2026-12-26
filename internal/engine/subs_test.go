package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/ass"
	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
)

type subTG struct{ files map[string]string }

func (f *subTG) Ready() bool { return true }
func (f *subTG) Search(context.Context, []string, []string, time.Time) (l []tg.File, _ error) {
	for n := range f.files {
		l = append(l, tg.File{Name: n, Parsed: tg.ParseName(n), Date: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)})
	}
	slices.SortFunc(l, func(a, b tg.File) int { return strings.Compare(a.Name, b.Name) })
	return
}
func (f *subTG) Find(ctx context.Context, _ []string, w tg.Want, _ []string, _ time.Time, src string) ([]tg.File, error) {
	all, _ := f.Search(ctx, nil, nil, time.Time{})
	all = slices.DeleteFunc(all, func(x tg.File) bool { return !w.Match(x.Parsed) })
	tg.SortFiles(all, src)
	return all, nil
}
func (f *subTG) Download(_ context.Context, x tg.File) ([]byte, error) {
	return []byte(f.files[x.Name]), nil
}
func (f *subTG) SendSelf(context.Context, string) error { return nil }

func srt(who string, shift time.Duration) string {
	var b strings.Builder
	for i := range 40 {
		at := time.Duration(i*7+i%5)*time.Second + shift
		f := func(d time.Duration) string {
			return fmt.Sprintf("%02d:%02d:%02d,%03d", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60, d.Milliseconds()%1000)
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s：这是第%d句简体对白，们说话\n\n", i+1, f(at), f(at+2*time.Second), who, i+1)
	}
	return b.String()
}

func TestSubSources(t *testing.T) {
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		out := `{"notes":["1. 通顺","有漏译"],"best":1,"text":"建议用第一份"}`
		if strings.Contains(string(b), "文件名") {
			out = `{"files":[{"i":1,"same":true,"episode":1,"platform":"桜都字幕组","lang":"chs"},{"i":2,"same":false,"episode":1,"platform":"","lang":"chs"}]}`
			if !strings.Contains(string(b), `1. [Sakurato] FX Kurumi - 01 [CHS].ass`) {
				t.Errorf("交给 AI 的文件名不对：%s", b)
			}
		}
		c, _ := json.Marshal(out)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", c)
	}))
	defer ai.Close()
	dir, root := t.TempDir(), t.TempDir()
	cfg, _ := config.Open(dir)
	c := cfg.Get()
	c.Root = root
	c.AIs = []config.AI{{ID: "1", Kind: "openai", BaseURL: ai.URL, Key: "k", Model: "m"}}
	if err := cfg.Set(c); err != nil {
		t.Fatal(err)
	}
	f := &subTG{files: map[string]string{
		"CHS_FX戰士久留美 01_Crunchyroll.ass":      srt("CR", 0),
		"CHS_FX戰士久留美 02_Crunchyroll.ass":      srt("CR", 0),
		"CHS_FX戰士久留美 01_Netflix.srt":          srt("网飞", 3*time.Second),
		"CHT_FX戰士久留美 01_Bilibili.srt":         srt("B站", 0),
		"[Sakurato] FX Kurumi - 01 [CHS].ass": srt("桜都", 0),
		"别的番 花絮 01.srt":                       srt("无关", 0),
	}}
	e, err := New(dir, cfg, f)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	e.now = func() time.Time { return now }
	e.save(func(s *State) {
		sh := &Show{ID: "b1", Name: "FX 战士久留美", Season: 1, Eps: map[string]*Ep{}, Subject: bangumi.Subject{NameCN: "FX战士久留美", Date: "2026-10-01", Episodes: []bangumi.Episode{{Ep: 1, Sort: 1}, {Ep: 2, Sort: 2}}}}
		for n := 1.0; n <= 2; n++ {
			v := filepath.Join(root, fmt.Sprintf("FX S01E%02.0f.mp4", n))
			_ = os.WriteFile(v, nil, 0o644)
			sh.Eps[EpKey(n)] = &Ep{N: n, State: EpDone, Video: v, DoneAt: now.Add(-time.Hour)}
		}
		s.Shows["b1"] = sh
	})
	ctx := context.Background()
	e.subtitlesDue(ctx) // 自动选 CR，并顺便列出来源
	sh := e.show("b1")
	if x := sh.Eps[EpKey(1)]; x.Sub.State != SubTelegram || x.Sub.Key != "tg|cr|chs" {
		t.Fatalf("自动选择不对：%+v", x.Sub)
	}
	var got []string
	for _, s := range sh.Subs {
		got = append(got, fmt.Sprintf("%s %s %v %v", s.Key, s.Platform, s.Eps, s.AI))
	}
	want := "tg|cr|chs Crunchyroll（CR） [1 2] false;tg|netflix|chs Netflix（网飞） [1] false;tg|桜都字幕组|chs 桜都字幕组 [1] true;tg|bglobal|cht B-Global（哔哩哔哩国际版） [1] false"
	if strings.Join(got, ";") != want {
		t.Fatalf("来源列表：\n%s\n应为\n%s", strings.Join(got, ";"), want)
	}

	// 整部番改用网飞：第 1 集换掉，第 2 集网飞还没有，先保留原来的，出来后自动换。
	if err := e.PickSub("b1", -1, "tg|netflix|chs"); err != nil {
		t.Fatal(err)
	}
	e.subtitlesDue(ctx)
	text := func(n float64) string {
		b, _ := os.ReadFile(e.show("b1").Eps[EpKey(n)].Sub.File)
		x, err := ass.Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		return x.Lines()[0].Text
	}
	if !strings.HasPrefix(text(1), "网飞") || !strings.HasPrefix(text(2), "CR") {
		t.Fatal(text(1), text(2))
	}
	if x := e.show("b1").Eps[EpKey(2)]; x.Sub.Temp == "" || x.Sub.State != SubTelegram {
		t.Fatalf("%+v", x.Sub)
	}
	f.files["CHS_FX戰士久留美 02_Netflix.srt"] = srt("网飞", 0)
	e.subtitlesDue(ctx)
	if !strings.HasPrefix(text(2), "CR") {
		t.Error("没到重试时间就换了")
	}
	now = now.Add(time.Hour)
	e.subtitlesDue(ctx)
	if x := e.show("b1").Eps[EpKey(2)]; !strings.HasPrefix(text(2), "网飞") || x.Sub.Temp != "" {
		t.Errorf("指定的来源出来后没有换上：%+v", x.Sub)
	}

	// 只改一集。
	if err := e.PickSub("b1", 1, "tg|桜都字幕组|chs"); err != nil {
		t.Fatal(err)
	}
	e.subtitlesDue(ctx)
	if !strings.HasPrefix(text(1), "桜都") || !strings.HasPrefix(text(2), "网飞") {
		t.Error(text(1), text(2))
	}
	if e.PickSub("b1", -1, "tg|nothing|chs") == nil {
		t.Error("不存在的来源没有报错")
	}

	// 对比：网飞整体晚 3 秒，要能对齐到同一行。
	cmp, err := e.CompareSubs(ctx, "b1", 1, []string{"tg|cr|chs", "tg|netflix|chs", "tg|bglobal|cht"})
	if err != nil || len(cmp.Rows) != 40 || !strings.HasPrefix(cmp.Rows[5].Cells[0], "CR：这是第6句") || !strings.HasPrefix(cmp.Rows[5].Cells[1], "网飞：这是第6句") || !strings.HasPrefix(cmp.Rows[5].Cells[2], "B站：这是第6句") {
		t.Fatalf("%v %d %+v", err, len(cmp.Rows), cmp.Rows[:min(6, len(cmp.Rows))])
	}
	v, err := e.JudgeSubs(ctx, "b1", 1, []string{"tg|cr|chs", "tg|netflix|chs"})
	if err != nil || v.Best != 0 || v.Notes[0] != "通顺" {
		t.Fatalf("%v %+v", err, v)
	}
}

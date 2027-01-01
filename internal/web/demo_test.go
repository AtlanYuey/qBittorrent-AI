package web

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/chatgpt/fakegpt"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/engine"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
	"github.com/AtlanYuey/qBittorrent-AI/internal/tg"
)

type demoTG map[string]string

func (f demoTG) Ready() bool { return true }
func (f demoTG) Search(context.Context, []string, []string, time.Time) (l []tg.File, _ error) {
	for n := range f {
		l = append(l, tg.File{Name: n, Parsed: tg.ParseName(n), Date: time.Now().Add(-26 * time.Hour)})
	}
	slices.SortFunc(l, func(a, b tg.File) int { return strings.Compare(a.Name, b.Name) })
	return
}
func (f demoTG) Find(ctx context.Context, _ []string, w tg.Want, _ []string, _ time.Time, src string) ([]tg.File, error) {
	all, _ := f.Search(ctx, nil, nil, time.Time{})
	all = slices.DeleteFunc(all, func(x tg.File) bool { return !w.Match(x.Parsed) })
	tg.SortFiles(all, src)
	return all, nil
}
func (f demoTG) Download(_ context.Context, x tg.File) ([]byte, error) { return []byte(f[x.Name]), nil }
func (f demoTG) SendSelf(context.Context, string) error                { return nil }

// TestDemo 不是测试：用 AY_DEMO 指定的数据文件夹运行一个主端，字幕频道是假的，供检查界面时使用。
func TestDemo(t *testing.T) {
	dir := os.Getenv("AY_DEMO")
	if dir == "" {
		t.Skip("没有设置 AY_DEMO")
	}
	a := []string{"又爆仓了……", "这次我一定要把钱赢回来", "二十五倍杠杆，全部押上", "等一下，久留美！", "先看看图表再说", "没有时间犹豫了", "汇率开始动了", "拜托，再涨一点就好", "我听见钱的声音了", "这就是外汇的世界"}
	b := []string{"我又被强制平仓了……", "这一次我必定会将失去的金钱全部夺回", "使用二十五倍的杠杆，将全部资金投入进去", "请等一等，久留美！", "请先看过走势图之后再决定", "已经没有犹豫的时间了", "汇率开始出现变动了", "求求你，只要再上涨一点点就可以了", "我听到了金钱的声音", "这便是外汇的世界"}
	srt := func(l []string, shift int) string {
		var s strings.Builder
		for i := range 120 {
			at := i*9 + i%4 + shift
			fmt.Fprintf(&s, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,500\n%s\n\n", i+1, at/60, at%60, (at+3)/60, (at+3)%60, l[i%len(l)])
		}
		return s.String()
	}
	f := demoTG{}
	for n := 1; n <= 12; n++ {
		f[fmt.Sprintf("CHS_FX戰士久留美 %02d_Crunchyroll.ass", n)] = srt(a, 0)
		if n <= 9 {
			f[fmt.Sprintf("CHS_FX戰士久留美 %02d_Netflix.srt", n)] = srt(b, 2)
		}
		if n > 2 {
			f[fmt.Sprintf("CHT_FX戰士久留美 %02d_Bilibili.srt", n)] = srt(a, 0)
		}
		if n <= 4 {
			f[fmt.Sprintf("[Sakurato] FX Kurumi - %02d [CHS].ass", n)] = srt(b, 0)
		}
	}
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(dir, cfg, f)
	if err != nil {
		t.Fatal(err)
	}
	gpt := fakegpt.New()
	defer gpt.Close()
	gpt.Full = "gpt-6.2-luna"
	gpt.Answer = func(string, string, string) string {
		return `{"reply":"《FX 战士久留美》目前播到第 12 集，已经全部下好，字幕也配齐了。","actions":[]}`
	}
	e.GPT.Issuer, e.GPT.API = gpt.URL, gpt.URL+"/v1"
	// 真的去读各个资源站，但不拿结果去下载。
	e.Latest = func(ctx context.Context, l []source.Site) []source.Item { e.Hub.Latest(ctx, l); return nil }
	e.Fetch = func(context.Context, source.Query, []source.Site) ([]source.Item, map[string]error) { return nil, nil }
	s := New(dir, cfg, e, tg.New(dir))
	s.Version = "2.5.2"
	auto := true
	s.Autostart = func(v *bool) (bool, bool) {
		if v != nil {
			auto = *v
		}
		return auto, auto
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go e.Run(ctx)
	<-ctx.Done()
	s.Close()
}

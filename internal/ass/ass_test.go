package ass

import (
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/traditionalchinese"

	"github.com/AtlanYuey/qBittorrent-AI/internal/mkv"
)

const sample = `[Script Info]
Title: test
ScriptType: v4.00+
PlayResX: 640
PlayResY: 360

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,20,&H00FFFFFF,&H0000FFFF,&H00000000,&H7F404040,-1,0,0,0,100,100,0,0,1,2,1,2,20,20,18,0
Style: Sign_A,Arial,16,&H00FFFFFF,&H0000FFFF,&H00000000,&H7F404040,0,0,0,0,100,100,0,0,1,1,0,8,10,10,40,0

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:03.50,Default,久留美,0000,0000,0000,,这次我一定要把钱赢回来，{\i1}真的{\i0}
Dialogue: 0,0:00:04.00,0:00:05.00,Default,,0,0,0,,{\fs24\fnSimHei\an8}上方对白, 带逗号
Dialogue: 1,0:00:04.00,0:00:06.00,Default,,0,0,0,,{\pos(320,90)\fs12\bord1\clip(10,10,200,100)}爆仓
Dialogue: 1,0:00:04.00,0:00:06.00,Default,,0,0,0,,{\p1\pos(0,0)}m 0 0 l 100 0 100 50 0 50{\p0}
Dialogue: 0,0:00:07.00,0:00:08.00,Sign_A,,0,0,0,,外汇交易
`

func TestRestyle(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	d, s := f.Restyle(DefaultLook())
	if d != 2 || s != 3 {
		t.Errorf("对白 %d 屏幕字 %d", d, s)
	}
	out := string(f.Bytes())
	for _, want := range []string{
		"PlayResX: 3840", "PlayResY: 2160",
		"Style: Default,AtlanYuey Sans R SC SemiBold,185,&H00FFFFFF,&H0000FFFF,&H00000000,&H7F404040,-1,0,0,0,100,100,0,0,1,6,0,2,60,60,60,0",
		"Style: Default-画面字,Arial,120,", // 20 × 6
		"Style: Sign_A,Arial,96,",
		`Default,久留美,0,0,0,,这次我一定要把钱赢回来，{\i1}真的{\i0}`,
		`{\an8}上方对白, 带逗号`,
		`Default-画面字,,0,0,0,,{\pos(1920,540)\fs72\bord6\clip(60,60,1200,600)}爆仓`,
		`m 0 0 l 600 0 600 300 0 300{\p0}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("缺少：%s", want)
		}
	}
	if t.Failed() {
		t.Log(out)
	}
	if f.Script() != "chs" {
		t.Error("应识别为简体：", f.Script())
	}
}

func TestSRTAndEncoding(t *testing.T) {
	srt := "1\r\n00:00:01,000 --> 00:00:02,500\r\n<i>這次我一定要把錢贏回來</i>\r\n第二行 &amp; 測試\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n{\\an8}軟體記憶體不足\r\n"
	b5, _ := traditionalchinese.Big5.NewEncoder().Bytes([]byte(srt))
	for name, b := range map[string][]byte{"utf8": []byte(srt), "big5": b5} {
		f, err := Parse(b)
		if err != nil {
			t.Fatal(name, err)
		}
		if f.Script() != "cht" {
			t.Errorf("%s 应识别为繁体：%q", name, f.Script())
		}
		f.Simplify()
		f.Restyle(DefaultLook())
		out := string(f.Bytes())
		for _, w := range []string{`0:00:01.00,0:00:02.50,Default,,0,0,0,,{\i1}这次我一定要把钱赢回来{\i0}\N第二行 & 测试`, `{\an8}软件内存不足`, "Style: Default,AtlanYuey Sans R SC SemiBold,185,"} {
			if !strings.Contains(out, w) {
				t.Errorf("%s 缺少 %s\n%s", name, w, out)
			}
		}
	}
}

func TestOffset(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var ref, sub []time.Duration
	at := 5 * time.Second
	for i := 0; i < 320; i++ {
		at += time.Duration(800+r.Intn(5000)) * time.Millisecond
		ref = append(ref, at)
		if r.Intn(10) < 8 { // 两边断句不完全一样
			sub = append(sub, at-7400*time.Millisecond+time.Duration(r.Intn(160)-80)*time.Millisecond)
		} else {
			sub = append(sub, at+time.Duration(r.Intn(3000))*time.Millisecond)
		}
	}
	d, m := Offset(ref, sub, 2*time.Minute)
	if (d-7400*time.Millisecond).Abs() > 60*time.Millisecond || m < 0.6 {
		t.Errorf("偏移 %v 匹配 %.2f", d, m)
	}
	var other []time.Duration
	at = 0
	for i := 0; i < 300; i++ {
		at += time.Duration(500+r.Intn(6000)) * time.Millisecond
		other = append(other, at)
	}
	if _, m := Offset(ref, other, 2*time.Minute); m > 0.35 {
		t.Errorf("无关字幕不该匹配：%.2f", m)
	}
}

// 用 ffmpeg 生成真实 MKV，验证提取结果和 ffmpeg 一致。
func TestMKV(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg")
	}
	dir := t.TempDir()
	a, b, v := filepath.Join(dir, "a.ass"), filepath.Join(dir, "b.srt"), filepath.Join(dir, "v.mkv")
	os.WriteFile(a, []byte(sample), 0o644)
	os.WriteFile(b, []byte("1\n00:00:01,000 --> 00:00:02,500\nHello there\n\n2\n00:00:08,000 --> 00:00:09,000\nSecond\n"), 0o644)
	out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:d=12:r=24", "-f", "lavfi", "-i", "sine=d=12", "-i", a, "-i", b,
		"-map", "0", "-map", "1", "-map", "2", "-map", "3", "-c:v", "libx264", "-preset", "ultrafast", "-c:s:0", "ass", "-c:s:1", "srt",
		"-metadata:s:s:0", "language=chi", "-metadata:s:s:0", "title=简体中文", "-metadata:s:s:1", "language=eng", v).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	tr, err := mkv.Subtitles(v)
	if err != nil || len(tr) != 2 {
		t.Fatalf("%v %+v", err, tr)
	}
	if tr[0].Lang != "chi" || tr[0].Name != "简体中文" || !tr[0].IsASS() || tr[1].Codec != "S_TEXT/UTF8" {
		t.Errorf("轨道信息不对：%+v", tr[0])
	}
	f, err := FromMKV(tr[0])
	if err != nil || len(f.Events) != 5 {
		t.Fatalf("%v %d", err, len(f.Events))
	}
	// ffmpeg 封装时会把所有轨道一起后移几毫秒（音频编码器延迟），以 ffprobe 读到的时间为准。
	raw, _ := exec.Command("ffprobe", "-v", "error", "-select_streams", "s:0", "-show_entries", "packet=pts_time", "-of", "csv=p=0", v).Output()
	want := parseTime(strings.Fields(string(raw))[0])
	if e := f.Events[0]; e.Start != want || e.End-e.Start != 2500*time.Millisecond || !strings.HasPrefix(e.Text, "这次我") || e.Name != "久留美" {
		t.Errorf("%+v", e)
	}
	g, err := FromMKV(tr[1])
	if err != nil || len(g.Events) != 2 || (g.Events[1].Start-8*time.Second).Abs() > 10*time.Millisecond || g.Events[1].Text != "Second" {
		t.Errorf("%v %+v", err, g)
	}
}

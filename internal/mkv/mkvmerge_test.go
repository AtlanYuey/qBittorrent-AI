package mkv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 多数字幕组用 mkvmerge 封装，字幕默认 zlib 压缩。
func TestMkvmerge(t *testing.T) {
	for _, x := range []string{"mkvmerge", "ffmpeg"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("没有 " + x)
		}
	}
	d := t.TempDir()
	p := func(n string) string { return filepath.Join(d, n) }
	head := "[Script Info]\nScriptType: v4.00+\nPlayResX: 1920\nPlayResY: 1080\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize\nStyle: Default,Arial,60\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
	os.WriteFile(p("a.ass"), []byte(head+"Dialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,这次我一定要把钱赢回来，"+strings.Repeat("赢回来", 40)+"\nDialogue: 0,0:00:09.50,0:00:11.00,Default,,0,0,0,,第二句\n"), 0o644)
	os.WriteFile(p("b.srt"), []byte("1\n00:00:02,000 --> 00:00:04,000\nHello\n"), 0o644)
	if b, err := exec.Command("ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:d=20:r=24", "-f", "lavfi", "-i", "sine=d=20", "-c:v", "libx264", "-preset", "ultrafast", p("v.mp4")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	for _, comp := range []string{"zlib", "none"} {
		out := p(comp + ".mkv")
		cmd := exec.Command("mkvmerge", "-q", "-o", out, p("v.mp4"), "--language", "0:zh-Hans", "--track-name", "0:简体中文", "--compression", "0:"+comp, p("a.ass"), "--language", "0:en", "--compression", "0:"+comp, p("b.srt"))
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8") // 否则 mkvmerge 会丢掉中文轨道名
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		l, err := Subtitles(out)
		if err != nil || len(l) != 2 {
			t.Fatalf("%s：%v，%d 条轨道", comp, err, len(l))
		}
		a := l[0]
		if a.Lang != "zh-Hans" || a.Name != "简体中文" || !strings.Contains(a.Header, "PlayResX: 1920") || len(a.Cues) != 2 {
			t.Fatalf("%s：%+v", comp, a)
		}
		if c := a.Cues[1]; !strings.HasSuffix(c.Text, ",第二句") || (c.Start-9500*time.Millisecond).Abs() > 20*time.Millisecond || c.End-c.Start != 1500*time.Millisecond {
			t.Errorf("%s：%+v", comp, c)
		}
		if l[1].Cues[0].Text != "Hello" {
			t.Errorf("%s：%+v", comp, l[1])
		}
	}
}

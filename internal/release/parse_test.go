package release

import (
	"fmt"
	"testing"
)

func TestParse(t *testing.T) {
	// 标题均取自 2026-12 各站的真实结果。
	cases := []struct{ title, want string }{
		{"[Nix-Raws] FX 战士久留美 / FX 战士久留美 / FX戦士くるみちゃん / FX Senshi Kurumi chan S01E12 [CR WEB-DL 1080p AVC AAC][简繁内封]", "Nix-Raws|CR|1080|内封|S+T|1|12|v1|false"},
		{"[ANi] FX Senshi KURUMICHAN / FX 戰士久留美 - 12 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]", "ANi|Baha|1080|内嵌|T|0|12|v1|false"},
		{"[桜都字幕组] FX战士久留美 / FX Senshi Kurumi-chan [11][1080P][简繁内封]", "桜都字幕组||1080|内封|S+T|0|11|v1|false"},
		{"[桜都字幕组] FX战士久留美 / FX Senshi Kurumi-chan [11][1080P][繁体内嵌]", "桜都字幕组||1080|内嵌|T|0|11|v1|false"},
		{"【TSDM字幕组】[FX战士久留美][04][MP4][WebRip][HEVC 10bit 1080p AAC][简日双语内嵌][FX Senshi Kurumi-chan][FX戦士くるみちゃん]", "TSDM字幕组||1080|内嵌|S|0|4|v1|false"},
		{"[爱恋&漫猫字幕组][10月新番][FX战士久留美][FX Senshi Kurumi-chan][10][1080p][MP4][GB][简中]", "爱恋&漫猫字幕组||1080|内嵌|S|0|10|v1|false"},
		{"[樱桃花字幕组]FX战士久留美 FX Senshi Kurumi-chan - 12 [1080p][简日内嵌]", "樱桃花字幕组||1080|内嵌|S|0|12|v1|false"},
		{"[LoliHouse] FX战士久留美 / FX Senshi Kurumi-chan - 06v2 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]", "LoliHouse||1080|内封|S+T|0|6|v2|false"},
		{"[绿茶字幕组] FX战士久留美 / FX Senshi Kurumi-chan [01v2][WebRip][1080p][简日内嵌]", "绿茶字幕组||1080|内嵌|S|0|1|v2|false"},
		{"[Erai-raws] FX Senshi Kurumi-chan - 12 [1080p CR WEBRip HEVC AAC][MultiSub][5524D92A]", "Erai-raws|CR|1080|内封||0|12|v1|false"},
		{"[SubsPlease] FX Senshi Kurumi-chan - 12 (1080p) [FEDF3EFE].mkv", "SubsPlease|CR|1080|||0|12|v1|false"},
		{"[黒ネズミたち] FX 戰士久留美 / FX Senshi Kurumi-chan - 12 (Baha 1920x1080 AVC AAC MP4)", "黒ネズミたち|Baha|1080|内嵌|T|0|12|v1|false"},
		{"[黒ネズミたち] 重生者的魔法一定要特別 第二季 / Kikansha no Mahou wa Tokubetsu desu 2nd Season - 24 (B-Global 1920x1080 HEVC AAC MKV)", "黒ネズミたち|B-Global|1080|||2|24|v1|false"},
		{"FX Fighter Kurumi chan S01E12 My Position 1080p CR WEB-DL DUAL AAC2.0 H.264-VARYG (FX Senshi Kurumi-chan, Dual-Audio, Multi-Subs)", "VARYG|CR|1080|内封||1|12|v1|false"},
		{"FX战士久留美 日英双语多国字幕 FX Fighter Kurumi chan S01 1080p CR WEB-DL DUAL AAC2.0 H.264 Dual-Audio Multi-Subs-VARYG", "VARYG|CR|1080|内封||1|-1|v1|true"},
		{"[AnoZu] FX Fighter Kurumi-chan S01 1080p CR WEB-DL Dual-Audio DDP 2.0 H.264 | FX Senshi Kurumi-chan (Batch)", "AnoZu|CR|1080|||1|-1|v1|true"},
		{"[LoliHouse] 某番 / Foo - 01-12 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕][Fin]", "LoliHouse||1080|内封|S+T|0|-1|v1|true"},
		{"[某组][某番][01-12 END][1080p][简体内嵌]", "某组||1080|内嵌|S|0|-1|v1|true"},
	}
	for _, c := range cases {
		in := Parse(c.title)
		l := ""
		if in.CHS {
			l = "S"
		}
		if in.CHT {
			if l != "" {
				l += "+"
			}
			l += "T"
		}
		got := fmt.Sprintf("%s|%s|%d|%s|%s|%d|%g|v%d|%v", in.Group, in.Source, in.Resolution, in.SubForm, l, in.Season, in.Episode, in.Version, in.Batch)
		if got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.title, got, c.want)
		}
	}
	if !Parse("[Yameii] FX Fighter Kurumi-chan - S01E12 [English Dub] [CR WEB-DL 1080p H264 AAC] [540D7F2D] (FX Senshi Kurumi-chan)").Dub {
		t.Error("应识别为英语配音")
	}
	if !Parse("[shincaps] FX Senshi Kurumi-chan - 12 (BS11 1920x1080 MPEG2 AAC).ts").TVRaw {
		t.Error("应识别为电视录制")
	}
	if n := SeasonOf("重生者的魔法一定要特別 第二季"); n != 2 {
		t.Error("季数", n)
	}
}

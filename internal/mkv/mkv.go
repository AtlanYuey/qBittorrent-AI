// Package mkv 从 Matroska 文件里读取文本字幕轨，不依赖 ffmpeg。
package mkv

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// Track 是一条文本字幕轨。
type Track struct {
	Number   uint64
	Codec    string // S_TEXT/ASS、S_TEXT/UTF8……
	Lang     string
	Name     string
	Header   string // ASS 头（CodecPrivate）
	Cues     []Cue
	compress int // -1 无，0 zlib，3 去头
	strip    []byte
}

// Cue 是一条字幕。
type Cue struct {
	Start, End time.Duration
	Text       string
}

// IsASS 判断是不是 ASS / SSA。
func (t Track) IsASS() bool {
	return strings.HasPrefix(t.Codec, "S_TEXT/ASS") || strings.HasPrefix(t.Codec, "S_TEXT/SSA") || t.Codec == "S_ASS" || t.Codec == "S_SSA"
}

const (
	idEBML, idSegment, idInfo, idTracks, idCluster = 0x1A45DFA3, 0x18538067, 0x1549A966, 0x1654AE6B, 0x1F43B675
	idCues, idSeekHead, idTags, idChapters         = 0x1C53BB6B, 0x114D9B74, 0x1254C367, 0x1043A770
	idAttachments                                  = 0x1941A469
)

// ErrNotMKV 表示文件不是 Matroska。
var ErrNotMKV = errors.New("不是 MKV 文件")

type reader struct {
	f   *os.File
	br  *bufio.Reader
	pos int64
}

func (r *reader) read(p []byte) error {
	n, err := io.ReadFull(r.br, p)
	r.pos += int64(n)
	return err
}

func (r *reader) skip(n int64) error {
	if n <= int64(r.br.Buffered()) {
		_, err := r.br.Discard(int(n))
		r.pos += n
		return err
	}
	r.pos += n
	if _, err := r.f.Seek(r.pos, io.SeekStart); err != nil {
		return err
	}
	r.br.Reset(r.f)
	return nil
}

func (r *reader) vint(keep bool) (v uint64, n int, err error) {
	b, err := r.br.ReadByte()
	if err != nil {
		return 0, 0, err
	}
	r.pos++
	n = 1
	for m := byte(0x80); m != 0 && b&m == 0; m >>= 1 {
		n++
	}
	if n > 8 {
		return 0, n, errors.New("MKV 结构损坏")
	}
	v = uint64(b)
	if !keep {
		v &= (1 << (8 - n)) - 1
	}
	ones := v == (1<<(8-n))-1
	for i := 1; i < n; i++ {
		b, err := r.br.ReadByte()
		if err != nil {
			return 0, n, err
		}
		r.pos++
		v = v<<8 | uint64(b)
		ones = ones && b == 0xFF
	}
	if !keep && ones {
		return math.MaxUint64, n, nil // 长度未知
	}
	return v, n, nil
}

func (r *reader) elem() (id uint64, size int64, err error) {
	id, _, err = r.vint(true)
	if err != nil {
		return
	}
	s, _, err := r.vint(false)
	if err != nil {
		return
	}
	if s == math.MaxUint64 {
		return id, -1, nil
	}
	return id, int64(s), nil
}

func (r *reader) bytes(n int64) ([]byte, error) {
	if n < 0 || n > 64<<20 {
		return nil, fmt.Errorf("MKV 元素过大：%d", n)
	}
	b := make([]byte, n)
	return b, r.read(b)
}

func uintOf(b []byte) (v uint64) {
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return
}

// walk 遍历一段内存里的子元素。
func walk(b []byte, fn func(id uint64, data []byte)) {
	for len(b) > 0 {
		id, n := mvint(b, true)
		if n == 0 {
			return
		}
		b = b[n:]
		sz, n := mvint(b, false)
		if n == 0 {
			return
		}
		b = b[n:]
		if sz > uint64(len(b)) {
			sz = uint64(len(b))
		}
		fn(id, b[:sz])
		b = b[sz:]
	}
}

func mvint(b []byte, keep bool) (uint64, int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n := 1
	for m := byte(0x80); b[0]&m == 0; m >>= 1 {
		n++
	}
	if len(b) < n {
		return 0, 0
	}
	v := uint64(b[0])
	if !keep {
		v &= (1 << (8 - n)) - 1
	}
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[i])
	}
	return v, n
}

// Subtitles 读出所有文本字幕轨及内容。
func Subtitles(path string) ([]Track, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := &reader{f: f, br: bufio.NewReaderSize(f, 64<<10)}
	id, size, err := r.elem()
	if err != nil || id != idEBML || size < 0 {
		return nil, ErrNotMKV
	}
	if err := r.skip(size); err != nil {
		return nil, err
	}
	id, _, err = r.elem()
	if err != nil || id != idSegment {
		return nil, ErrNotMKV
	}
	scale := uint64(1_000_000)
	tracks := map[uint64]*Track{}
	seenTracks := false
	var clusterTime uint64
	for {
		id, size, err := r.elem()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, err
		}
		switch id {
		case idCluster:
			if seenTracks && len(tracks) == 0 {
				return nil, nil // 没有文本字幕轨，不必扫完整个文件
			}
			continue // 进入 Cluster，子元素在同一层循环里处理
		case idInfo:
			b, err := r.bytes(size)
			if err != nil {
				return nil, err
			}
			walk(b, func(id uint64, d []byte) {
				if id == 0x2AD7B1 {
					scale = uintOf(d)
				}
			})
		case idTracks:
			b, err := r.bytes(size)
			if err != nil {
				return nil, err
			}
			seenTracks = true
			walk(b, func(id uint64, d []byte) {
				if id == 0xAE {
					if t := parseTrack(d); t != nil {
						tracks[t.Number] = t
					}
				}
			})
		case 0xE7: // Cluster 时间码
			b, err := r.bytes(size)
			if err != nil {
				return nil, err
			}
			clusterTime = uintOf(b)
		case 0xA0: // BlockGroup（字幕都放在这里，因为需要时长）
			start := r.pos
			var block []byte
			dur := uint64(0)
			for r.pos < start+size {
				id, sz, err := r.elem()
				if err != nil || sz < 0 {
					return collect(tracks), nil
				}
				switch id {
				case 0xA1:
					tn, n, err := r.vint(false)
					if err != nil {
						return collect(tracks), nil
					}
					if tracks[tn] == nil {
						if err := r.skip(sz - int64(n)); err != nil {
							return nil, err
						}
						continue
					}
					b, err := r.bytes(sz - int64(n))
					if err != nil {
						return collect(tracks), nil
					}
					block = append([]byte{byte(tn)}, b...)
				case 0x9B:
					b, err := r.bytes(sz)
					if err != nil {
						return collect(tracks), nil
					}
					dur = uintOf(b)
				default:
					if err := r.skip(sz); err != nil {
						return nil, err
					}
				}
			}
			if len(block) > 4 {
				addCue(tracks[uint64(block[0])], block[1:], clusterTime, dur, scale)
			}
		case 0xA3: // SimpleBlock
			tn, n, err := r.vint(false)
			if err != nil {
				return collect(tracks), nil
			}
			if t := tracks[tn]; t != nil {
				b, err := r.bytes(size - int64(n))
				if err != nil {
					return collect(tracks), nil
				}
				addCue(t, b, clusterTime, 0, scale)
				continue
			}
			if err := r.skip(size - int64(n)); err != nil {
				return nil, err
			}
		default:
			if size < 0 {
				return collect(tracks), nil
			}
			if err := r.skip(size); err != nil {
				return nil, err
			}
		}
	}
	return collect(tracks), nil
}

func parseTrack(d []byte) *Track {
	t := &Track{Lang: "eng", compress: -1}
	typ := uint64(0)
	var bcp string
	walk(d, func(id uint64, b []byte) {
		switch id {
		case 0xD7:
			t.Number = uintOf(b)
		case 0x83:
			typ = uintOf(b)
		case 0x86:
			t.Codec = strings.TrimRight(string(b), "\x00")
		case 0x22B59C:
			t.Lang = strings.TrimRight(string(b), "\x00")
		case 0x22B59D:
			bcp = strings.TrimRight(string(b), "\x00")
		case 0x536E:
			t.Name = strings.TrimRight(string(b), "\x00")
		case 0x63A2:
			t.Header = string(b)
		case 0x6D80: // ContentEncodings
			walk(b, func(id uint64, b []byte) {
				if id != 0x6240 {
					return
				}
				walk(b, func(id uint64, b []byte) {
					if id != 0x5034 {
						return
					}
					t.compress = 0
					walk(b, func(id uint64, b []byte) {
						if id == 0x4254 {
							t.compress = int(uintOf(b))
						} else if id == 0x4255 {
							t.strip = append([]byte(nil), b...)
						}
					})
				})
			})
		}
	})
	if bcp != "" {
		t.Lang = bcp
	}
	if typ != 0x11 || !(t.IsASS() || t.Codec == "S_TEXT/UTF8") || t.Number > 255 {
		return nil
	}
	if t.compress == 0 {
		// CodecPrivate 也可能被压缩。
		if b, err := inflate([]byte(t.Header)); err == nil {
			t.Header = string(b)
		}
	}
	return t
}

func inflate(b []byte) ([]byte, error) {
	z, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(z, 16<<20))
}

func addCue(t *Track, b []byte, cluster, dur, scale uint64) {
	if t == nil || len(b) < 3 {
		return
	}
	rel := int64(int16(uint16(b[0])<<8 | uint16(b[1])))
	data := b[3:]
	switch t.compress {
	case 0:
		if x, err := inflate(data); err == nil {
			data = x
		}
	case 3:
		data = append(append([]byte(nil), t.strip...), data...)
	}
	start := time.Duration((int64(cluster) + rel) * int64(scale))
	t.Cues = append(t.Cues, Cue{Start: start, End: start + time.Duration(dur*scale), Text: strings.TrimRight(string(data), "\x00")})
}

func collect(m map[uint64]*Track) []Track {
	var out []Track
	for _, t := range m {
		sort.SliceStable(t.Cues, func(a, b int) bool { return t.Cues[a].Start < t.Cues[b].Start })
		out = append(out, *t)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Number < out[b].Number })
	return out
}

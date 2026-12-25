// Package pic 处理用户发来的图片：统一格式、去掉附带信息，并把长图切成 AI 看得清的小块。
package pic

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxPixels = 120e6
	maxSide   = 16000
	tileSide  = 1560 // 大多数模型会把更大的图缩小，小字就看不清了
	overlap   = 140
	maxTiles  = 12
)

func decode(b []byte) (image.Image, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("认不出这种图片，请用 PNG、JPG、WebP 或 BMP")
	}
	if float64(c.Width)*float64(c.Height) > maxPixels || c.Width < 8 || c.Height < 8 {
		return nil, errors.New("图片尺寸不合适")
	}
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("图片打不开，可能已损坏")
	}
	return m, nil
}

func scale(m image.Image, w, h int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src) // 透明处垫白
	draw.CatmullRom.Scale(out, out.Bounds(), m, m.Bounds(), draw.Over, nil)
	return out
}

func encode(m image.Image, q int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, &jpeg.Options{Quality: q})
	return b.Bytes()
}

func fit(w, h int, k float64) (int, int) {
	return max(1, int(float64(w)*k+0.5)), max(1, int(float64(h)*k+0.5))
}

// Normalize 把图片转成 JPEG，并生成一张缩略图。
func Normalize(raw []byte) (full, thumb []byte, err error) {
	m, err := decode(raw)
	if err != nil {
		return nil, nil, err
	}
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	k := min(1, float64(maxSide)/float64(max(w, h)))
	fw, fh := fit(w, h, k)
	full = encode(scale(m, fw, fh), 92)
	k = min(1, 720/float64(max(w, h)))
	if h > w*3 || w > h*3 { // 长图按短边缩放，不然缩略图里什么都看不清
		k = min(1, 360/float64(min(w, h)), 4000/float64(max(w, h)))
	}
	tw, th := fit(w, h, k)
	return full, encode(scale(m, tw, th), 82), nil
}

// Tiles 把一张图切成若干块给 AI 看，相邻两块有重叠，不会把一行字从中间切断后丢掉。
func Tiles(b []byte) ([][]byte, error) {
	m, err := decode(b)
	if err != nil {
		return nil, err
	}
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	k := 1.0
	count := func(n int) int { // 这个长度要切几块
		if n <= tileSide {
			return 1
		}
		return (n - overlap + tileSide - overlap - 1) / (tileSide - overlap)
	}
	for {
		tw, th := fit(w, h, k)
		if count(tw)*count(th) <= maxTiles {
			break
		}
		k *= 0.9
	}
	w, h = fit(w, h, k)
	s := scale(m, w, h)
	cols, rows := count(w), count(h)
	var out [][]byte
	span := func(i, n, total int) (int, int) {
		if n == 1 {
			return 0, total
		}
		size := (total + overlap*(n-1) + n - 1) / n
		a := i * (size - overlap)
		return a, min(total, a+size)
	}
	for r := range rows {
		y0, y1 := span(r, rows, h)
		for c := range cols {
			x0, x1 := span(c, cols, w)
			out = append(out, encode(s.SubImage(image.Rect(x0, y0, x1, y1)), 90))
		}
	}
	return out, nil
}

package main

// 文字渲染：把字符串用 x/image 光栅化成单通道位图，缓存成纹理后再画成
// 一个带 alpha 的四边形。字符串（时间、菜单项）数量有限，按 (字号,文本)
// 缓存即可，改动时重新光栅化，代价可以忽略。

import (
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"unsafe"

	gl "github.com/go-gl/gl/v3.3-core/gl"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type textGlyph struct {
	tex *Texture
	w   int32
	h   int32
}

type TextRenderer struct {
	font   *opentype.Font
	faces  map[int]font.Face
	cache  map[string]*textGlyph
	order  []string
	prog   *Program
	shadow *Program
	quad   *Quad
}

func findFontFile() (string, error) {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		windir := os.Getenv("WINDIR")
		if windir == "" {
			windir = `C:\Windows`
		}
		candidates = []string{
			filepath.Join(windir, "Fonts", "msyh.ttc"),   // 微软雅黑（含中文）
			filepath.Join(windir, "Fonts", "msyhbd.ttc"),
			filepath.Join(windir, "Fonts", "simhei.ttf"), // 黑体
			filepath.Join(windir, "Fonts", "segoeui.ttf"),
		}
	case "darwin":
		candidates = []string{
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/Helvetica.ttc",
			"/System/Library/Fonts/SFNS.ttf",
			"/System/Library/Fonts/Supplemental/Arial.ttf",
		}
	default:
		candidates = []string{
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("找不到可用字体")
}

func loadFont() (*opentype.Font, error) {
	p, err := findFontFile()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(p), ".ttc") {
		coll, err := opentype.ParseCollection(data)
		if err == nil && coll.NumFonts() > 0 {
			f, err := coll.Font(0)
			if err == nil {
				return f, nil
			}
		}
	}
	return opentype.Parse(data)
}

func newTextRenderer(quad *Quad) (*TextRenderer, error) {
	f, err := loadFont()
	if err != nil {
		return nil, err
	}
	prog, err := newProgram(vsFullscreen, fsText)
	if err != nil {
		return nil, err
	}
	sh, err := newProgram(vsFullscreen, fsTextShadow)
	if err != nil {
		return nil, err
	}
	return &TextRenderer{
		font:   f,
		faces:  map[int]font.Face{},
		cache:  map[string]*textGlyph{},
		prog:   prog,
		shadow: sh,
		quad:   quad,
	}, nil
}

func (tr *TextRenderer) face(size int) font.Face {
	if f, ok := tr.faces[size]; ok {
		return f
	}
	f, err := opentype.NewFace(tr.font, &opentype.FaceOptions{
		Size:    float64(size),
		DPI:     72, // Size 直接按像素计
		Hinting: font.HintingFull,
	})
	if err != nil {
		f, _ = opentype.NewFace(tr.font, &opentype.FaceOptions{Size: float64(size), DPI: 72})
	}
	tr.faces[size] = f
	return f
}

func (tr *TextRenderer) glyph(text string, size int) *textGlyph {
	key := fmt.Sprintf("%d|%s", size, text)
	if g, ok := tr.cache[key]; ok {
		return g
	}
	face := tr.face(size)
	bounds, _ := font.BoundString(face, text)
	w := (bounds.Max.X - bounds.Min.X).Ceil()
	h := (bounds.Max.Y - bounds.Min.Y).Ceil()
	if w <= 0 || h <= 0 {
		g := &textGlyph{w: 0, h: 0}
		tr.cache[key] = g
		return g
	}
	pad := 2
	img := image.NewAlpha(image.Rect(0, 0, w+pad*2, h+pad*2))
	d := font.Drawer{
		Dst:  img,
		Src:  image.White,
		Face: face,
		Dot: fixed.Point26_6{
			X: bounds.Min.X,
			Y: -bounds.Min.Y,
		},
	}
	d.DrawString(text)

	// Alpha 已经是画布范围内的灰度，直接上传成 R8
	data := make([]byte, 0, img.Rect.Dx()*img.Rect.Dy())
	_ = data
	tex := newAlphaTexture(int32(img.Rect.Dx()), int32(img.Rect.Dy()), unsafe.Pointer(&img.Pix[0]))

	// 简单 FIFO 淘汰，避免无限增长
	if len(tr.order) > 220 {
		k := tr.order[0]
		tr.order = tr.order[1:]
		if old, ok := tr.cache[k]; ok {
			old.tex.destroy()
			delete(tr.cache, k)
		}
	}
	g := &textGlyph{tex: tex, w: int32(w), h: int32(h)}
	tr.cache[key] = g
	tr.order = append(tr.order, key)
	return g
}

// Measure 返回文字在给定字号下的像素宽度与高度。
func (tr *TextRenderer) Measure(text string, size int) (float32, float32) {
	g := tr.glyph(text, size)
	return float32(g.w), float32(g.h)
}

// Align 文字水平对齐方式
type Align int

const (
	AlignLeft Align = iota
	AlignRight
	AlignCenter
)

// Draw 在 (x,y) 处绘制文字，(x,y) 是文字包围盒的左上角（随对齐方式变化）。
func (tr *TextRenderer) Draw(text string, x, y float32, size int, col [4]float32, opacity float32, align Align, fbW, fbH int32) float32 {
	if text == "" || opacity <= 0.001 {
		return 0
	}
	g := tr.glyph(text, size)
	if g.w == 0 || g.h == 0 {
		return 0
	}
	w := float32(g.w)
	switch align {
	case AlignRight:
		x -= w
	case AlignCenter:
		x -= w * 0.5
	}
	// 阴影
	if opacity > 0.2 {
		setClip(x-2, y-2, w+4, float32(g.h)+4, fbH)
		tr.shadow.use()
		tr.shadow.u2f("uRes", float32(fbW), float32(fbH))
		tr.shadow.u4f("uBox", x, y+1.6, x+w, y+1.6+float32(g.h))
		tr.shadow.u1f("uOpacity", opacity)
		g.tex.bind(0)
		tr.shadow.u1i("uTex", 0)
		gl.Enable(gl.BLEND)
		gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
		tr.quad.draw()
	}
	setClip(x-1, y-1, w+2, float32(g.h)+2, fbH)
	tr.prog.use()
	tr.prog.u2f("uRes", float32(fbW), float32(fbH))
	tr.prog.u4f("uBox", x, y, x+w, y+float32(g.h))
	tr.prog.u4f("uColor", col[0], col[1], col[2], col[3])
	tr.prog.u1f("uOpacity", opacity)
	g.tex.bind(0)
	tr.prog.u1i("uTex", 0)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	tr.quad.draw()
	return w
}

var _ = draw.Draw // 保持 image/draw 导入（Alpha 图直接使用 Pix）

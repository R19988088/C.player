package main

// 极简 GL 封装：着色器程序、纹理、帧缓冲、全屏四边形。
// 所有绘制都基于 gl_VertexID 生成的全屏四边形，配合 viewport + scissor
// 只光栅化面板所在区域，因此即使有多个玻璃面板也不会重复着色全屏。

import (
	"fmt"
	"strings"
	"unsafe"

	gl "github.com/go-gl/gl/v3.3-core/gl"
)

// ---------------------------------------------------------------- 程序

type Program struct {
	id    uint32
	loc   map[string]int32
	fsSrc string
	vsSrc string
}

func compileShader(stage uint32, src string) (uint32, error) {
	s := gl.CreateShader(stage)
	cs, free := gl.Strs(src + "\x00")
	defer free()
	gl.ShaderSource(s, 1, cs, nil)
	gl.CompileShader(s)
	var ok int32
	gl.GetShaderiv(s, gl.COMPILE_STATUS, &ok)
	if ok == 0 {
		log := shaderLog(s)
		gl.DeleteShader(s)
		return 0, fmt.Errorf("着色器编译失败: %s", log)
	}
	return s, nil
}

func shaderLog(s uint32) string {
	var n int32
	gl.GetShaderiv(s, gl.INFO_LOG_LENGTH, &n)
	if n <= 1 {
		return "(no log)"
	}
	buf := make([]byte, n)
	gl.GetShaderInfoLog(s, n, nil, &buf[0])
	return strings.TrimRight(string(buf), "\x00")
}

func progLog(p uint32) string {
	var n int32
	gl.GetProgramiv(p, gl.INFO_LOG_LENGTH, &n)
	if n <= 1 {
		return "(no log)"
	}
	buf := make([]byte, n)
	gl.GetProgramInfoLog(p, n, nil, &buf[0])
	return strings.TrimRight(string(buf), "\x00")
}

func newProgram(vsSrc, fsSrc string) (*Program, error) {
	vs, err := compileShader(gl.VERTEX_SHADER, vsSrc)
	if err != nil {
		return nil, err
	}
	fs, err := compileShader(gl.FRAGMENT_SHADER, fsSrc)
	if err != nil {
		return nil, err
	}
	p := gl.CreateProgram()
	gl.AttachShader(p, vs)
	gl.AttachShader(p, fs)
	gl.LinkProgram(p)
	var ok int32
	gl.GetProgramiv(p, gl.LINK_STATUS, &ok)
	gl.DeleteShader(vs)
	gl.DeleteShader(fs)
	if ok == 0 {
		log := progLog(p)
		gl.DeleteProgram(p)
		return nil, fmt.Errorf("程序链接失败: %s", log)
	}
	return &Program{id: p, loc: map[string]int32{}, vsSrc: vsSrc, fsSrc: fsSrc}, nil
}

func (p *Program) use() { gl.UseProgram(p.id) }

func (p *Program) loc_(name string) int32 {
	if l, ok := p.loc[name]; ok {
		return l
	}
	cname, free := gl.Strs(name + "\x00")
	l := gl.GetUniformLocation(p.id, *cname) // Strs 返回的是 **uint8，解引用得到 C 字符串
	free()
	p.loc[name] = l
	return l
}

func (p *Program) u1i(name string, v int32)     { gl.Uniform1i(p.loc_(name), v) }
func (p *Program) u1f(name string, v float32)   { gl.Uniform1f(p.loc_(name), v) }
func (p *Program) u2f(name string, x, y float32) {
	gl.Uniform2f(p.loc_(name), x, y)
}
func (p *Program) u3f(name string, x, y, z float32) {
	gl.Uniform3f(p.loc_(name), x, y, z)
}
func (p *Program) u4f(name string, x, y, z, w float32) {
	gl.Uniform4f(p.loc_(name), x, y, z, w)
}

// ---------------------------------------------------------------- 纹理

type Texture struct {
	id   uint32
	W, H int32
}

func newTexture(w, h int32, data unsafe.Pointer, filter int32) *Texture {
	t := &Texture{W: w, H: h}
	gl.GenTextures(1, &t.id)
	gl.BindTexture(gl.TEXTURE_2D, t.id)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, filter)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filter)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, data)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	return t
}

// newAlphaTexture 上传单通道（R8）灰度位图，用于文字。
func newAlphaTexture(w, h int32, data unsafe.Pointer) *Texture {
	t := &Texture{W: w, H: h}
	gl.GenTextures(1, &t.id)
	gl.BindTexture(gl.TEXTURE_2D, t.id)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.R8, w, h, 0, gl.RED, gl.UNSIGNED_BYTE, data)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	return t
}

func (t *Texture) bind(unit uint32) {
	gl.ActiveTexture(gl.TEXTURE0 + unit)
	gl.BindTexture(gl.TEXTURE_2D, t.id)
}

func (t *Texture) destroy() {
	if t != nil && t.id != 0 {
		gl.DeleteTextures(1, &t.id)
		t.id = 0
	}
}

// ---------------------------------------------------------------- 帧缓冲

type Framebuffer struct {
	FBO  uint32
	Tex  *Texture
	W, H int32
}

func newFramebuffer(w, h int32) *Framebuffer {
	f := &Framebuffer{W: w, H: h, Tex: &Texture{W: w, H: h}}
	gl.GenTextures(1, &f.Tex.id)
	gl.BindTexture(gl.TEXTURE_2D, f.Tex.id)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.GenFramebuffers(1, &f.FBO)
	gl.BindFramebuffer(gl.FRAMEBUFFER, f.FBO)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, f.Tex.id, 0)
	gl.DrawBuffer(gl.COLOR_ATTACHMENT0)
	if st := gl.CheckFramebufferStatus(gl.FRAMEBUFFER); st != gl.FRAMEBUFFER_COMPLETE {
		panic(fmt.Sprintf("帧缓冲不完整: 0x%x", st))
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	return f
}

func (f *Framebuffer) resize(w, h int32) {
	if f == nil || (f.W == w && f.H == h) {
		return
	}
	f.W, f.H = w, h
	gl.BindTexture(gl.TEXTURE_2D, f.Tex.id)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.BindTexture(gl.TEXTURE_2D, 0)
}

func (f *Framebuffer) bind() {
	gl.BindFramebuffer(gl.FRAMEBUFFER, f.FBO)
	gl.Viewport(0, 0, f.W, f.H)
}

func (f *Framebuffer) destroy() {
	if f == nil {
		return
	}
	gl.DeleteFramebuffers(1, &f.FBO)
	f.Tex.destroy()
}

// ---------------------------------------------------------------- 全屏四边形

type Quad struct{ vao uint32 }

func newQuad() *Quad {
	q := &Quad{}
	gl.GenVertexArrays(1, &q.vao) // 只需要一个空的 VAO，坐标由 gl_VertexID 生成
	return q
}

func (q *Quad) draw() {
	gl.BindVertexArray(q.vao)
	gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
	gl.BindVertexArray(0)
}

// ---------------------------------------------------------------- 视口裁剪

// 内容区相对整窗的左上偏移（自绘投影占用的透明边距）。
// UI 一律按内容区坐标绘制，这里统一加偏移，并保证 Y 轴翻转按整窗高度算。
var clipOffX, clipOffY int32

// setClip 用左上角为原点的像素矩形设置视口与裁剪框。
func setClip(x, y, w, h float32, fbH int32) {
	ix := int32(x+0.5) + clipOffX
	iy := int32(y+0.5) + clipOffY
	iw := int32(w + 0.5)
	ih := int32(h + 0.5)
	if iw <= 0 || ih <= 0 {
		return
	}
	total := fbH + 2*clipOffY
	gl.Viewport(ix, total-iy-ih, iw, ih)
	gl.Enable(gl.SCISSOR_TEST)
	gl.Scissor(ix, total-iy-ih, iw, ih)
}

func clipAll(fbW, fbH int32) {
	gl.Viewport(clipOffX, clipOffY, fbW, fbH)
	gl.Disable(gl.SCISSOR_TEST)
}

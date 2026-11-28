package main

// 玻璃面板 / 圆角实体 / 图标的绘制入口。

import (
	"fmt"
	"os"

	gl "github.com/go-gl/gl/v3.3-core/gl"
)

// GlassStyle 描述一块玻璃的物理参数（全部是真实物理量，没有观感系数）。
type GlassStyle struct {
	Thickness float32  // 最大厚度（px）
	Bevel     float32  // 边缘倒角半径（px）
	Dome      float32  // 顶面拱高（px）
	Radius    float32  // 圆角半径 / 球冠半径（px）
	IorR      float32  // 折射率 @656nm
	IorG      float32  // 折射率 @589nm
	IorB      float32  // 折射率 @486nm
	Sigma     [3]float32 // 吸收系数 (1/px)，对应 R/G/B 吸收
	SceneDepth float32 // 玻璃与画面的距离（px）
	Rough     float32  // 粗糙度 0..1（只影响内部散射）
	Opacity   float32  // 整体不透明度
	Shape     int32    // 0 = 圆角厚板, 1 = 球冠
}

// 默认是一块普通冕牌玻璃（BK7）的真实色散值：656nm 1.5145 / 589nm 1.5187 / 486nm 1.5254
func defaultGlass() GlassStyle {
	return GlassStyle{
		Thickness: 30,
		Bevel:     26,
		Dome:      6,
		Radius:    26,
		IorR:      1.5145,
		IorG:      1.5187,
		IorB:      1.5254,
		Sigma:     [3]float32{0.010, 0.006, 0.008},
		SceneDepth: 18,
		Rough:     0.11,
		Opacity:   1.0,
	}
}

type Ripple struct {
	X, Y   float32
	Radius float32
	Amp    float32
}

type GlassRenderer struct {
	prog  *Program
	rr    *Program
	icon  *Program
	shad  *Program
	quad  *Quad
	fbW   int32
	fbH   int32
	Rip   []Ripple
}

func newGlassRenderer(quad *Quad) (*GlassRenderer, error) {
	gp, err := newProgram(vsFullscreen, fsGlass)
	if err != nil {
		return nil, err
	}
	rr, err := newProgram(vsFullscreen, fsRoundRect)
	if err != nil {
		return nil, err
	}
	ic, err := newProgram(vsFullscreen, fsIcon)
	if err != nil {
		return nil, err
	}
	sh, err := newProgram(vsFullscreen, fsShadow)
	if err != nil {
		return nil, err
	}
	return &GlassRenderer{
		prog: gp, rr: rr, icon: ic, shad: sh, quad: quad,
		fbW: 1, fbH: 1,

	}, nil
}

func (g *GlassRenderer) setSize(w, h int32) { g.fbW, g.fbH = w, h }

// WindowShadow 在整窗范围内画一圈投影：SDF 圆角矩形 + 高斯衰减，
// 单次绘制、无分层色阶，也不随窗口激活状态变化。
func (g *GlassRenderer) WindowShadow(winW, winH int32, rect [4]float32, radius, blur, alpha, dy float32) {
	gl.Viewport(0, 0, winW, winH)
	gl.Disable(gl.SCISSOR_TEST)
	g.shadowPass(winW, winH, rect, radius, blur, alpha, dy, 0, 0)
}

// Shadow 在内容区坐标系里画一块柔影（菜单等浮层用），不改变视口。
func (g *GlassRenderer) Shadow(x0, y0, x1, y1, radius, blur, alpha, dy float32) {
	pad := blur * 2.2
	setClip(x0-pad, y0-pad, (x1-x0)+pad*2, (y1-y0)+pad*2, g.fbH)
	g.shadowPass(g.fbW, g.fbH, [4]float32{x0, y0, x1, y1}, radius, blur, alpha, dy,
		float32(clipOffX), float32(clipOffY))
}

func (g *GlassRenderer) shadowPass(winW, winH int32, rect [4]float32, radius, blur, alpha, dy, ox, oy float32) {
	if os.Getenv("GLASSPLAYER_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "shadowPass quad=%v shad=%v prog=%v\n", g.quad, g.shad, g.shad != nil)
	}
	g.shad.use()
	g.shad.u2f("uWin", float32(winW), float32(winH))
	g.shad.u4f("uRect", rect[0], rect[1], rect[2], rect[3])
	g.shad.u1f("uRadius", radius)
	g.shad.u1f("uBlur", blur)
	g.shad.u1f("uAlpha", alpha)
	g.shad.u2f("uOffset", 0, dy)
	g.shad.u2f("uOrigin", ox, oy)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	g.quad.draw()
}

// Glass 在给定矩形内绘制一块液态玻璃，折射其下方的视频画面。
func (g *GlassRenderer) Glass(x0, y0, x1, y1 float32, st GlassStyle, scene *Texture) {
	// 裁剪范围要含边缘（折射取样在外面但绘制只在面板内，预留 2px 给 AA）
	setClip(x0-2, y0-2, x1-x0+4, y1-y0+4, g.fbH)
	g.prog.use()
	g.prog.u2f("uRes", float32(g.fbW), float32(g.fbH))
	g.prog.u4f("uRect", x0, y0, x1, y1)
	g.prog.u1f("uRadius", st.Radius)
	g.prog.u1f("uThickness", st.Thickness)
	g.prog.u1f("uBevel", st.Bevel)
	g.prog.u1f("uDome", st.Dome)
	g.prog.u1f("uIorR", st.IorR)
	g.prog.u1f("uIorG", st.IorG)
	g.prog.u1f("uIorB", st.IorB)
	g.prog.u3f("uSigma", st.Sigma[0], st.Sigma[1], st.Sigma[2])
	g.prog.u1f("uSceneDepth", st.SceneDepth)
	g.prog.u1f("uRough", st.Rough)
	g.prog.u1i("uShape", st.Shape)
	g.prog.u1f("uOpacity", st.Opacity)
	n := len(g.Rip)
	if n > 4 {
		n = 4
	}
	g.prog.u1i("uRippleCount", int32(n))
	for i := 0; i < n; i++ {
		r := g.Rip[i]
		g.prog.u4f("uRipples["+itoa("", i, "]"), r.X, r.Y, maxf(r.Radius, 1), r.Amp)
	}
	scene.bind(0)
	g.prog.u1i("uScene", 0)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	g.quad.draw()
}

func (g *GlassRenderer) RoundRect(x0, y0, x1, y1, radius float32, col [4]float32, opacity float32) {
	g.roundRect(x0, y0, x1, y1, radius, 0, col, opacity)
}

// RoundRectStroke 画一条宽度为 w 的圆角描边（窗口 1px 细边用）。
func (g *GlassRenderer) RoundRectStroke(x0, y0, x1, y1, radius, w float32, col [4]float32, opacity float32) {
	g.roundRect(x0, y0, x1, y1, radius, w, col, opacity)
}

func (g *GlassRenderer) roundRect(x0, y0, x1, y1, radius, w float32, col [4]float32, opacity float32) {
	if opacity <= 0.001 {
		return
	}
	setClip(x0-1, y0-1, x1-x0+2, y1-y0+2, g.fbH)
	g.rr.use()
	g.rr.u2f("uRes", float32(g.fbW), float32(g.fbH))
	g.rr.u4f("uRect", x0, y0, x1, y1)
	g.rr.u1f("uRadius", radius)
	g.rr.u4f("uColor", col[0], col[1], col[2], col[3])
	g.rr.u1f("uOpacity", opacity)
	g.rr.u1f("uStroke", w)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	g.quad.draw()
}

func (g *GlassRenderer) Icon(x0, y0, x1, y1 float32, mode int32, col [4]float32, opacity float32) {
	if opacity <= 0.001 {
		return
	}
	setClip(x0-1, y0-1, x1-x0+2, y1-y0+2, g.fbH)
	g.icon.use()
	g.icon.u2f("uRes", float32(g.fbW), float32(g.fbH))
	g.icon.u4f("uBox", x0, y0, x1, y1)
	g.icon.u1i("uMode", mode)
	g.icon.u4f("uColor", col[0], col[1], col[2], col[3])
	g.icon.u1f("uOpacity", opacity)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	g.quad.draw()
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func clampf(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// easeOut 缓动，用于淡入淡出与回弹
func easeOut(t float32) float32 {
	t = clampf(t, 0, 1)
	return 1 - (1-t)*(1-t)*(1-t)
}

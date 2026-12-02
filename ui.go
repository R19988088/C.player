package main

// 自绘 UI：底部控制栏（上=进度条，下=播放/暂停）、右键音轨/字幕菜单、
// 窗口按钮。全部是可交互几何，并缓存矩形用于命中测试。

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"time"
	"unsafe"

	gl "github.com/go-gl/gl/v3.3-core/gl"
	"github.com/go-gl/glfw/v3.3/glfw"
)

// 窗口大小按内容分辨率定：不足 1080p 拉到 1080，超过 2K 压到 1440。
const (
	minContentHeight = 1080.0
	maxContentHeight = 1440.0
)

type menuItem struct {
	header  bool
	kind    int // 0 音频, 1 字幕, 2 关闭字幕
	label   string
	sub     string
	id      int64
	checked bool
}

type App struct {
	win    *glfw.Window
	player *Player

	quad   *Quad
	glass  *GlassRenderer
	text   *TextRenderer
	progV  *Program
	fb     *Framebuffer
	fbW    int32
	fbH    int32
	totW   int32 // 整窗尺寸（= 内容 + 两侧投影留白）
	totH   int32
	mg     int32 // 投影留白（物理像素）
	scale  float32
	winW   int32
	winH   int32

	// 鼠标 / 交互状态
	mx, my       float32
	inWindow     bool
	barHover     bool
	trackHover   bool
	playHover    bool
	lastMove     time.Time
	barT         float32 // 控制栏显示进度 0..1
	menuOpen     bool
	menuX, menuY float32
	items        []menuItem
	menuHover    int
	dragging     bool
	dragT        float64
	lastSeek     time.Time

	ripples []Ripple
	rippleT []float32

	// 布局缓存（fb 像素，左上角原点）
	bar        [4]float32
	track      [4]float32
	play       [4]float32
	menuRect   [4]float32
	menuItemR  [][4]float32
	winBtnR    [][4]float32
	winBtnHover int

	fsX, fsY, fsW, fsH int

	forceW, forceH int32 // 拖动窗口时由系统消息给出的即时尺寸
	inResize       bool  // 正在拖动尺寸（不算 fps、不触发自截帧）
	ar             float64
	lastAR         time.Time
	fitKey         float64 // 已经按哪个「比例 + 目标高度」调过窗口

	// 播放位置记忆
	curFile  string
	resume   *resumeStore
	resumeAt float64
	lastSave time.Time

	// 画面内拖拽移动窗口 / 长按加速
	holdDrag  bool
	dragMoved bool
	turbo     bool
	pressAt   time.Time
	pressX    float32
	pressY    float32

	// 顶部标题
	title  string
	titleT float32

	frames int
	fps    float64
	lastFPS time.Time
}

func NewApp(win *glfw.Window, p *Player) (*App, error) {
	quad := newQuad()
	gr, err := newGlassRenderer(quad)
	if err != nil {
		return nil, err
	}
	tx, err := newTextRenderer(quad)
	if err != nil {
		return nil, err
	}
	pv, err := newProgram(vsFullscreen, fsVideo)
	if err != nil {
		return nil, err
	}
	app := &App{
		win: win, player: p, quad: quad, glass: gr, text: tx, progV: pv,
		lastMove: time.Now(), lastFPS: time.Now(),
		menuHover: -1, winBtnHover: -1,
		resume: newResumeStore(),
	}
	installContextMenu(app)
	installResizeHooks(func() float64 { return app.ar }, app.paintDuringResize)
	return app, nil
}

// OpenFile 换片：加载、记下标题、准备恢复上次的播放位置。
func (a *App) OpenFile(path string) {
	a.savePosition()
	a.player.Load(path)
	a.SetTitle(path)
	a.win.SetTitle(appTitle + " — " + path)
	a.curFile = path
	a.resumeAt = a.resume.get(path) // <=0 表示没有记录
	a.lastSave = time.Now()
}

// savePosition 把当前位置记下来并落盘。
func (a *App) savePosition() {
	if a.curFile == "" {
		return
	}
	pos, dur := a.player.TimePos(), a.player.Duration()
	if a.player.Ended() || (pos > 1 && dur > 0 && pos > dur-2) {
		a.resume.set(a.curFile, 0) // 看到结尾就当看完，下次从头放
	} else if pos > 1 && dur > 0 {
		a.resume.set(a.curFile, pos)
	}
	a.resume.flush()
	a.lastSave = time.Now()
}

// restorePosition 视频时长就绪后跳回上次的位置（离结尾太近就从头放）。
func (a *App) restorePosition() {
	if a.resumeAt <= 0 {
		return
	}
	dur := a.player.Duration()
	if dur <= 0 {
		return
	}
	pos := a.resumeAt
	a.resumeAt = 0
	if pos < dur-10 {
		debugf("resume: seek %.1f / %.1f", pos, dur)
		a.player.SeekAbsolute(pos)
	}
}

// ------------------------------------------------------------------ 布局

func (a *App) layout() {
	s := a.scale
	W, H := float32(a.fbW), float32(a.fbH)
	ps := float32(42) * s                 // 圆按钮直径
	padBottom := float32(10) * s

	// 一条进度线 + 下面居中的一个圆按钮，没有面板
	th := float32(5) * s
	if a.trackHover || a.dragging {
		th = float32(9) * s
	}
	cy := H - padBottom - ps - float32(12)*s
	tw := W * 0.8                       // 宽度取窗口的 80%，居中
	tx := (W - tw) * 0.5
	a.track = [4]float32{tx, cy - th*0.5, tx + tw, cy + th*0.5}

	px := (W - ps) * 0.5                 // 播放按钮居中
	py := H - padBottom - ps
	a.play = [4]float32{px, py, px + ps, py + ps}

	// 悬停判定区：整条进度线到窗口底部
	a.bar = [4]float32{0, cy - float32(8)*s, W, H}
	a.play = [4]float32{px, py, px + ps, py + ps}

	// 窗口按钮（Windows 右上角三个）
	a.winBtnR = a.winBtnR[:0]
	if drawsWindowButtons() {
		bw := float32(46) * s
		bh := float32(32) * s
		right := W - float32(6)*s
		a.winBtnR = append(a.winBtnR,
			[4]float32{right - 3*bw, 0, right - 2*bw, bh},
			[4]float32{right - 2*bw, 0, right - bw, bh},
			[4]float32{right - bw, 0, right, bh},
		)
	}
}

// ------------------------------------------------------------------ 菜单内容

func (a *App) buildMenu() []menuItem {
	tracks := a.player.Tracks()
	var items []menuItem
	var audio, subs []Track
	for _, t := range tracks {
		switch t.Kind {
		case "audio":
			audio = append(audio, t)
		case "sub":
			subs = append(subs, t)
		}
	}

	items = append(items, menuItem{header: true, label: "音频"})
	if len(audio) <= 1 {
		label := "无音轨"
		if len(audio) == 1 {
			label = trackLabel(audio[0], 0)
		}
		items = append(items, menuItem{kind: 0, label: label, id: -1, checked: len(audio) == 1})
	} else {
		for i, t := range audio {
			items = append(items, menuItem{kind: 0, label: trackLabel(t, i), id: t.ID, checked: t.Selected})
		}
	}

	items = append(items, menuItem{header: true, label: "字幕"})
	anySelected := false
	for _, t := range subs {
		if t.Selected {
			anySelected = true
		}
	}
	items = append(items, menuItem{kind: 2, label: "关闭字幕", checked: !anySelected})
	for i, t := range subs {
		items = append(items, menuItem{kind: 1, label: trackLabel(t, i), id: t.ID, checked: t.Selected})
	}
	return items
}

func trackLabel(t Track, i int) string {
	name := t.Title
	if name == "" {
		name = t.Lang
	}
	if name == "" {
		name = fmt.Sprintf("音轨 %d", i+1)
		if t.Kind == "sub" {
			name = fmt.Sprintf("字幕 %d", i+1)
		}
	}
	extra := ""
	if t.Codec != "" {
		extra = t.Codec
	}
	if t.External {
		if extra != "" {
			extra += " · 外挂"
		} else {
			extra = "外挂"
		}
	}
	if extra != "" {
		return name + "  ·  " + extra
	}
	return name
}

func (a *App) openMenu() {
	a.items = a.buildMenu()
	if os.Getenv("GLASSPLAYER_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "openMenu items=%d at %.0f,%.0f fb=%v\n", len(a.items), a.mx, a.my, a.fb)
	}
	a.menuOpen = true
	a.menuX, a.menuY = a.mx, a.my
	a.menuHover = -1
	a.layoutMenu()
}

func (a *App) layoutMenu() {
	s := a.scale
	w := float32(280) * s
	pad := float32(8) * s
	rowH := float32(32) * s
	hdrH := float32(26) * s

	h := float32(0)
	for _, it := range a.items {
		if it.header {
			h += hdrH
		} else {
			h += rowH
		}
	}
	h += pad * 2
	h = minf(h, float32(a.fbH)*0.8)

	x0 := clampf(a.menuX, float32(10)*s, float32(a.fbW)-w-float32(10)*s)
	y0 := clampf(a.menuY, float32(34)*s, float32(a.fbH)-h-float32(10)*s)
	a.menuRect = [4]float32{x0, y0, x0 + w, y0 + h}

	a.menuItemR = a.menuItemR[:0]
	y := y0 + pad
	for _, it := range a.items {
		hh := rowH
		if it.header {
			hh = hdrH
		}
		a.menuItemR = append(a.menuItemR, [4]float32{x0 + pad*0.5, y, x0 + w - pad*0.5, y + hh})
		y += hh
	}
}

// ------------------------------------------------------------------ 命中测试

func inside(r [4]float32, x, y float32) bool {
	return x >= r[0] && x <= r[2] && y >= r[1] && y <= r[3]
}

func (a *App) itemAt(x, y float32) int {
	for i, r := range a.menuItemR {
		if i >= len(a.items) || a.items[i].header {
			continue
		}
		if inside(r, x, y) {
			return i
		}
	}
	return -1
}

func (a *App) winBtnAt(x, y float32) int {
	for i, r := range a.winBtnR {
		if inside(r, x, y) {
			return i
		}
	}
	return -1
}

// ------------------------------------------------------------------ 输入

func (a *App) OnCursor(x, y float64) {
	// GLFW 给的是整窗坐标，UI 一律按内容区算
	a.mx = float32(x) - float32(a.mg)
	a.my = float32(y) - float32(a.mg)
	a.inWindow = true
	a.lastMove = time.Now()

	// 按住左键在画面里拖动 → 交给系统窗口管理器移动窗口；
	// 只是点一下（没移动）就仍然算“点画面切换播放”。
	if a.holdDrag && !a.dragMoved {
		dx := a.mx - a.pressX
		dy := a.my - a.pressY
		if dx*dx+dy*dy > 25*a.scale*a.scale {
			a.dragMoved = true
			a.endTurbo()
			startWindowDrag()
		}
	}
}

func (a *App) OnMouseButton(button glfw.MouseButton, action glfw.Action) {
	if action != glfw.Press && action != glfw.Release {
		return
	}
	// 右键：系统标准的音轨/字幕菜单（Windows 走 WM_CONTEXTMENU，macOS 用 NSMenu）
	if button == glfw.MouseButtonRight && action == glfw.Release {
		items := a.buildMenu()
		if idx := platformContextMenu(winHWNDOf(a.win), items); idx >= 0 && idx < len(items) {
			a.applyItem(items[idx])
		}
		a.lastMove = time.Now()
		return
	}
	if button != glfw.MouseButtonLeft {
		return
	}

	if action == glfw.Release {
		if a.dragging {
			a.dragging = false
			a.seekToDrag()
			return
		}
		if a.holdDrag {
			a.holdDrag = false
			if a.turbo {
				a.endTurbo() // 长按加速松手：回到原速，不算点击
			} else if !a.dragMoved {
				a.player.TogglePause() // 只是点了一下画面
			}
			a.dragMoved = false
			return
		}
		return
	}

	// 按下
	if drawsWindowButtons() {
		if i := a.winBtnAt(a.mx, a.my); i >= 0 {
			switch i {
			case 0:
				a.win.Iconify()
			case 1:
				toggleMaximize(a.win)
			case 2:
				a.win.SetShouldClose(true)
			}
			return
		}
	}

	if a.menuOpen {
		if i := a.itemAt(a.mx, a.my); i >= 0 {
			a.applyItem(a.items[i])
		}
		a.menuOpen = false
		return
	}

	if a.barT > 0.05 && inside(a.play, a.mx, a.my) {
		a.player.TogglePause()
		a.spawnRipple((a.play[0]+a.play[2])*0.5, (a.play[1]+a.play[3])*0.5)
		return
	}
	if a.barT > 0.05 && a.trackHover {
		a.dragging = true
		a.dragT = a.trackFraction(a.mx)
		a.seekToDrag()
		return
	}
	// 点击画面：先记下按下位置，松手时没移动就切换播放/暂停，移动了就是拖窗口
	a.holdDrag = true
	a.dragMoved = false
	a.pressAt = time.Now()
	debugf("press: holdDrag start")
	a.pressX, a.pressY = a.mx, a.my
}

// 长按画面 0.45 秒进入 1.5 倍速，松手回到原速。
const (
	turboDelay = 450 * time.Millisecond
	turboSpeed = 1.5
)

func (a *App) endTurbo() {
	if !a.turbo {
		return
	}
	a.turbo = false
	a.player.SetSpeed(1)
	debugf("turbo: back to 1x")
}

func (a *App) trackFraction(x float32) float64 {
	w := a.track[2] - a.track[0]
	if w <= 1 {
		return 0
	}
	f := float64((x - a.track[0]) / w)
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return f
}

func (a *App) seekToDrag() {
	d := a.player.Duration()
	if d <= 0 {
		return
	}
	t := a.dragT * d
	a.player.SeekAbsolute(t)
	a.lastSeek = time.Now()
}

func (a *App) applyItem(it menuItem) {
	switch it.kind {
	case 0:
		if it.id > 0 {
			a.player.SelectAudio(it.id)
		}
	case 1:
		if it.id > 0 {
			a.player.SelectSub(it.id)
		}
	case 2:
		a.player.DisableSubChecked()
	}
}

func (a *App) spawnRipple(x, y float32) {
	a.ripples = append(a.ripples, Ripple{X: x, Y: y, Radius: 30 * a.scale, Amp: 9 * a.scale})
	a.rippleT = append(a.rippleT, 0)
	if len(a.ripples) > 4 {
		a.ripples = a.ripples[len(a.ripples)-4:]
		a.rippleT = a.rippleT[len(a.rippleT)-4:]
	}
}

func (a *App) OnKey(key glfw.Key, action glfw.Action, mods glfw.ModifierKey) {
	if action != glfw.Press {
		return
	}
	switch key {
	case glfw.KeySpace:
		a.player.TogglePause()
	case glfw.KeyRight:
		if mods&glfw.ModShift != 0 {
			a.player.SeekRelative(30)
		} else {
			a.player.SeekRelative(5)
		}
		a.lastMove = time.Now()
	case glfw.KeyLeft:
		if mods&glfw.ModShift != 0 {
			a.player.SeekRelative(-30)
		} else {
			a.player.SeekRelative(-5)
		}
		a.lastMove = time.Now()
	case glfw.KeyF:
		a.toggleFullscreen()
	case glfw.KeyM:
		a.player.ToggleMute()
	case glfw.KeyEscape:
		if a.menuOpen {
			a.menuOpen = false
			return
		}
		if a.isFullscreen() {
			a.toggleFullscreen()
		}
	}
}

// fitToAspect 让窗口按视频比例、并按内容分辨率定大小：
// 低于 1080p 的内容拉到 1080 高，高于 2K 的压到 1440 高。同一支视频只调一次，
// 之后用户自己拉伸就不再打扰。
func (a *App) fitToAspect() {
	if a.ar <= 0 || a.winW < 1 || a.winH < 1 {
		return
	}
	if a.isFullscreen() || isMaximized(a.win) {
		return
	}
	h := a.player.Height()
	if h <= 0 {
		return
	}
	h = math.Min(math.Max(h, minContentHeight), maxContentHeight)
	if key := a.ar*1000 + h; a.fitKey != key {
		a.fitKey = key
		// 窗口是 DPI 感知的无边框窗，SetSize 给的就是像素
		a.win.SetSize(int(math.Round(h*a.ar)), int(math.Round(h)))
	}
}

func (a *App) isFullscreen() bool {
	return a.win.GetMonitor() != nil
}

func (a *App) toggleFullscreen() {
	if a.win.GetMonitor() != nil {
		a.win.SetMonitor(nil, a.fsX, a.fsY, a.fsW, a.fsH, 0)
	} else {
		a.fsX, a.fsY = a.win.GetPos()
		a.fsW, a.fsH = a.win.GetSize()
		m := glfw.GetPrimaryMonitor()
		if m != nil {
			vs := m.GetVideoMode()
			a.win.SetMonitor(m, 0, 0, vs.Width, vs.Height, vs.RefreshRate)
		}
	}
}

// DisableSubChecked 是给菜单用的语义化入口
func (p *Player) DisableSubChecked() { p.DisableSub() }

// ------------------------------------------------------------------ 每帧

func (a *App) Frame(now time.Time, dt float32) {
	// 尺寸：contentScale 决定 UI 的像素密度（逻辑像素 → 物理像素）
	fw, fh := a.win.GetFramebufferSize()
	if a.forceW > 0 && a.forceH > 0 {
		fw, fh = int(a.forceW), int(a.forceH)
	}
	sx, _ := a.win.GetContentScale()
	if sx <= 0 {
		sx = 1
	}
	a.scale = sx
	a.totW, a.totH = int32(fw), int32(fh)
	a.mg = 0 // 投影完全交给系统（DWM），窗口内不再留白
	a.fbW, a.fbH = a.totW, a.totH
	if a.fbW < 1 || a.fbH < 1 {
		return
	}
	a.winW = int32(float32(a.fbW) / sx)
	a.winH = int32(float32(a.fbH) / sx)
	winScale = float64(sx)

	// 视频比例：窗口跟着它走（每 300ms 更新一次，拖动时读得不多）
	if now.Sub(a.lastAR) > 300*time.Millisecond {
		a.ar = a.player.Aspect()
		a.lastAR = now
		a.restorePosition()
		if a.ar > 0 && !a.inResize {
			a.fitToAspect()
		}
	}

	// 播放中每 15 秒记一次位置
	if a.curFile != "" && now.Sub(a.lastSave) > 15*time.Second {
		a.savePosition()
	}

	// 按住画面不动超过 0.45 秒 → 1.5 倍速（松手在 OnMouseButton 里还原）
	if a.holdDrag && !a.dragMoved && !a.turbo && !a.player.Paused() &&
		now.Sub(a.pressAt) > turboDelay {
		a.turbo = true
		a.player.SetSpeed(turboSpeed)
		debugf("turbo: 1.5x")
	}
	if a.fb == nil {
		a.fb = newFramebuffer(a.fbW, a.fbH)
	} else if a.fb.W != a.fbW || a.fb.H != a.fbH {
		a.fb.resize(a.fbW, a.fbH)
	}
	clipOffX, clipOffY = a.mg, a.mg
	setContentInset(a.mg)
	a.glass.setSize(a.fbW, a.fbH)
	a.layout()

	// 控制栏自动隐藏
	playing := !a.player.Paused()
	target := float32(0)
	if !playing || a.barHover || a.dragging || a.menuOpen || a.trackHover || a.playHover ||
		now.Sub(a.lastMove) < 2200*time.Millisecond {
		target = 1
	}
	if a.player.Duration() <= 0 {
		target = 0
	}
	k := minf(1, dt*9)
	a.barT += (target - a.barT) * k

	// 顶部标题：光标划到窗口上沿时浮出来
	titleTarget := float32(0)
	if a.title != "" && a.inWindow && a.my >= 0 && a.my < 78*a.scale {
		titleTarget = 1
	}
	a.titleT += (titleTarget - a.titleT) * minf(1, dt*10)
	if a.titleT < 0.002 {
		a.titleT = 0
	}

	// 涟漪衰减
	for i := range a.ripples {
		a.rippleT[i] += dt
		a.ripples[i].Amp *= float32(math.Exp(float64(-dt * 5.5)))
		if a.ripples[i].Amp < 0.15 {
			a.ripples[i].Amp = 0
		}
	}

	// hover 状态
	a.barHover = a.barT > 0.02 && inside(a.bar, a.mx, a.my)
	a.trackHover = a.barT > 0.02 && inside([4]float32{a.track[0] - 8, a.track[1] - 12, a.track[2] + 8, a.track[3] + 12}, a.mx, a.my)
	a.playHover = a.barT > 0.2 && inside(a.play, a.mx, a.my)
	a.winBtnHover = a.winBtnAt(a.mx, a.my)
	if a.menuOpen {
		a.menuHover = a.itemAt(a.mx, a.my)
	}

	// 拖动进度条：跟手显示 + 节流跳转
	if a.dragging {
		a.dragT = a.trackFraction(a.mx)
		if now.Sub(a.lastSeek) > 120*time.Millisecond {
			a.seekToDrag()
		}
	}

	// 1) mpv 渲染视频到 FBO
	a.fb.bind()
	a.player.RenderFrame(a.fb.FBO, a.fbW, a.fbH)

	// 2) 合成到默认帧缓冲
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	gl.Viewport(0, 0, a.totW, a.totH)
	gl.Disable(gl.SCISSOR_TEST)
	gl.ClearColor(0, 0, 0, 1)
	gl.Clear(gl.COLOR_BUFFER_BIT)

	// 内容底：没有视频时也是一块完整的窗口
	clipAll(a.fbW, a.fbH)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	a.glass.RoundRect(0, 0, float32(a.fbW), float32(a.fbH), 0,
		[4]float32{0.055, 0.060, 0.075, 1}, 1)

	a.drawVideo()

	// 3) 菜单由系统绘制（Win32 弹出菜单 / NSMenu），这里不画

	// 3.5) 顶部标题（光标划过上沿时出现，自带小投影）
	a.drawTitle()

	// 4) 控制栏
	a.drawBar()

	// 5) 窗口按钮
	if drawsWindowButtons() {
		a.drawWindowButtons()
	}


	// 开发用：把窗口内容读回来存成 PNG（不依赖屏幕截图）
	if shot := os.Getenv("GLASSPLAYER_SHOT"); shot != "" && a.frames > 2 && a.barT > 0.85 {
		px := make([]byte, int(a.fbW)*int(a.fbH)*4)
		gl.ReadPixels(clipOffX, clipOffY, a.fbW, a.fbH, gl.RGBA, gl.UNSIGNED_BYTE, unsafe.Pointer(&px[0]))
		img := image.NewRGBA(image.Rect(0, 0, int(a.fbW), int(a.fbH)))
		for y := 0; y < int(a.fbH); y++ {
			row := y * int(a.fbW) * 4
			dst := (int(a.fbH) - 1 - y) * int(a.fbW) * 4
			copy(img.Pix[dst:dst+int(a.fbW)*4], px[row:row+int(a.fbW)*4])
		}
		f, err := os.Create(shot)
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
		os.Setenv("GLASSPLAYER_SHOT", "")
	}

	a.frames++
	if now.Sub(a.lastFPS) > time.Second {
		a.fps = float64(a.frames) / now.Sub(a.lastFPS).Seconds()
		a.frames = 0
		a.lastFPS = now
	}
}

// paintDuringResize 在窗口被系统改变尺寸的瞬间就画出这一帧：
// 拖动边框/角时画面直接跟着手走，不用等鼠标松开。
func (a *App) paintDuringResize(cw, ch int32) {
	if a.fb == nil || a.inResize {
		return
	}
	a.inResize = true
	a.forceW, a.forceH = cw, ch
	t0 := time.Now()
	a.Frame(time.Now(), 1.0/60.0)
	a.forceW, a.forceH = 0, 0
	a.inResize = false
	a.win.SwapBuffers()
	if d := time.Now().Sub(t0); d > 25*time.Millisecond {
		debugf("resize paint %dx%d took %v", cw, ch, d)
	}
}
// SetTitle 记下当前视频标题（文件名），用来在顶部浮出显示。
func (a *App) SetTitle(path string) {
	name := path
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			name = path[i+1:]
			break
		}
	}
	a.title = name
}

func (a *App) drawTitle() {
	if a.titleT <= 0.01 || a.title == "" {
		return
	}
	s := a.scale
	sz := int(15 * s)
	maxW := float32(a.fbW) - 36*s
	txt := a.title
	if w, _ := a.text.Measure(txt, sz); w > maxW {
		r := []rune(txt)
		for len(r) > 1 {
			r = r[:len(r)-1]
			if w, _ := a.text.Measure(string(r)+"…", sz); w <= maxW {
				txt = string(r) + "…"
				break
			}
		}
	}
	clipAll(a.fbW, a.fbH)
	a.text.Draw(txt, 18*s, 12*s, sz, [4]float32{1, 1, 1, 0.95}, a.titleT, AlignLeft, a.fbW, a.fbH)
}

func (a *App) drawVideo() {
	if a.fb == nil || a.fb.Tex.id == 0 {
		return
	}
	clipAll(a.fbW, a.fbH)
	a.progV.use()
	a.progV.u2f("uRes", float32(a.fbW), float32(a.fbH))
	a.progV.u4f("uRect", 0, 0, float32(a.fbW), float32(a.fbH))
	a.progV.u1f("uRadius", 0)
	a.fb.Tex.bind(0)
	a.progV.u1i("uScene", 0)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	a.quad.draw()
}

func (a *App) glassRipples() []Ripple {
	n := 0
	for i := range a.ripples {
		if a.ripples[i].Amp > 0.2 {
			n++
		}
	}
	out := make([]Ripple, 0, n)
	for i := range a.ripples {
		if a.ripples[i].Amp > 0.2 {
			out = append(out, a.ripples[i])
		}
	}
	return out
}

func (a *App) drawBar() {
	if a.barT <= 0.01 || a.fb == nil {
		return
	}
	s := a.scale
	op := easeOut(a.barT)
	off := (1 - op) * 26 * s

	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	a.glass.Rip = nil

	// ---------------------------------------------------------------- 进度条
	dur := a.player.Duration()
	pos := a.player.TimePos()
	frac := float32(0)
	if a.dragging {
		frac = float32(a.dragT)
	} else if dur > 0 && pos > 0 {
		frac = float32(pos / dur)
	}
	frac = clampf(frac, 0, 1)

	tr := [4]float32{a.track[0], a.track[1] + off, a.track[2], a.track[3] + off}
	rr := (tr[3] - tr[1]) * 0.5
	// 未播放部分：一根真正的玻璃杆（不是半透明白线）
	gs := defaultGlass()
	gs.Radius = rr
	gs.Thickness = (tr[3] - tr[1]) * 0.86
	gs.Bevel = (tr[3] - tr[1]) * 0.5
	gs.Dome = 0
	gs.Rough = 0.08
	gs.SceneDepth = 8 * s
	gs.Opacity = op
	a.glass.Glass(tr[0], tr[1], tr[2], tr[3], gs, a.fb.Tex)
	// 已播放部分
	playedW := (tr[2] - tr[0]) * frac
	if playedW > 1.5 {
		a.glass.RoundRect(tr[0], tr[1], tr[0]+playedW, tr[3], rr, [4]float32{1, 1, 1, 0.95}, op)
	}
	// 手柄：悬停或拖动时出现
	if (a.trackHover || a.dragging) && dur > 0 {
		r := float32(5.5) * s
		if a.dragging {
			r = 6.5 * s
		}
		cx := tr[0] + playedW
		cy := (tr[1] + tr[3]) * 0.5
		a.glass.RoundRect(cx-r-2.5*s, cy-r-2.5*s, cx+r+2.5*s, cy+r+2.5*s, r+2.5*s,
			[4]float32{1, 1, 1, 0.18}, op)
		a.glass.RoundRect(cx-r, cy-r, cx+r, cy+r, r, [4]float32{1, 1, 1, 0.98}, op)
	}

	// ------------------------------------------------------- 播放/暂停（液态玻璃珠）
	pb := [4]float32{a.play[0], a.play[1] + off, a.play[2], a.play[3] + off}
	bs := defaultGlass()
	bs.Shape = 1                                  // 球冠 = 真实的平凸透镜
	bs.Radius = (pb[2] - pb[0]) * 0.5
	bs.Thickness = bs.Radius * 0.72               // 冠高
	bs.Bevel = 1
	bs.Dome = 0
	bs.Rough = 0.03
	bs.Sigma = [3]float32{0.006, 0.003, 0.005}
	bs.Opacity = op

	// 珠子下方的投影，让它真的"浮"在画面上
	a.glass.RoundRect(pb[0]+1*s, pb[1]+3*s, pb[2]+1*s, pb[3]+3*s, bs.Radius,
		[4]float32{0, 0, 0, 0.28}, op)
	a.glass.Glass(pb[0], pb[1], pb[2], pb[3], bs, a.fb.Tex)

	mode := int32(0)
	if !a.player.Paused() {
		mode = 1
	}
	pad := 7 * s
	// 图标先画一层暗影，亮画面里也看得清
	a.glass.Icon(pb[0]+pad, pb[1]+pad*0.9+1*s, pb[2]-pad, pb[3]-pad*0.9+1*s, mode,
		[4]float32{0, 0, 0, 0.45}, op)
	a.glass.Icon(pb[0]+pad, pb[1]+pad*0.9, pb[2]-pad, pb[3]-pad*0.9, mode,
		[4]float32{1, 1, 1, 0.98}, op)

	// 时间：只在悬停时出现，贴着按钮行右侧
	if (a.trackHover || a.barHover || a.dragging) && dur > 0 {
		cur := pos
		if a.dragging {
			cur = a.dragT * dur
		}
		txt := fmt.Sprintf("%s / %s", fmtTime(cur), fmtTime(dur))
		sz := int(11 * s)
		_, hh := a.text.Measure(txt, sz)
		ty := (pb[1]+pb[3])*0.5 - hh*0.5
		a.text.Draw(txt, a.track[2], ty, sz, [4]float32{1, 1, 1, 0.92}, op, AlignRight, a.fbW, a.fbH)
	}
	clipAll(a.fbW, a.fbH)
}

func (a *App) drawMenu() {
	s := a.scale
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)

	a.glass.Rip = nil
	mr := a.menuRect
	// 投影：一次 SDF 高斯衰减（不会出现分层色阶）
	a.glass.Shadow(mr[0], mr[1], mr[2], mr[3], 13*s, 18*s, 0.42, 7*s)
	// 1px 亮边 + 80% 白底，边界干净
	a.glass.RoundRect(mr[0]-0.5*s, mr[1]-0.5*s, mr[2]+0.5*s, mr[3]+0.5*s, 13.5*s,
		[4]float32{1, 1, 1, 0.9}, 1)
	a.glass.RoundRect(mr[0]+0.5*s, mr[1]+0.5*s, mr[2]-0.5*s, mr[3]-0.5*s, 13*s,
		[4]float32{0.985, 0.985, 0.992, 0.80}, 1)

	dark := [4]float32{0.11, 0.12, 0.15, 0.95}
	for i, it := range a.items {
		r := a.menuItemR[i]
		if it.header {
			a.text.Draw(it.label, r[0]+10*s, r[1]+5*s, int(12*s), [4]float32{0.35, 0.37, 0.42, 0.9}, 1, AlignLeft, a.fbW, a.fbH)
			continue
		}
		if i == a.menuHover {
			a.glass.RoundRect(r[0]+3*s, r[1]+1*s, r[2]-3*s, r[3]-1*s, 9*s, [4]float32{0, 0, 0, 0.07}, 1)
		}
		sz := int(14 * s)
		_, hh := a.text.Measure(it.label, sz)
		ty := (r[1]+r[3])*0.5 - hh*0.5
		a.text.Draw(it.label, r[0]+34*s, ty, sz, dark, 1, AlignLeft, a.fbW, a.fbH)
		if it.checked {
			ic := r[1] + (r[3]-r[1])*0.5 - 5*s
			a.glass.Icon(r[0]+8*s, ic, r[0]+18*s, ic+10*s, 6, [4]float32{0.15, 0.45, 0.95, 0.95}, 1)
		}
	}
	clipAll(a.fbW, a.fbH)
}

func (a *App) drawWindowButtons() {
	s := a.scale
	names := []int32{3, 4, 2}
	for i, r := range a.winBtnR {
		if a.winBtnHover == i {
			col := [4]float32{1, 1, 1, 0.12}
			if i == 2 {
				col = [4]float32{0.91, 0.16, 0.18, 0.95}
			}
			a.glass.RoundRect(r[0], r[1], r[2], r[3], 4*s, col, 1)
		}
		mode := names[i]
		if i == 1 && isMaximized(a.win) {
			mode = 5
		}
		a.glass.Icon(r[0]+13*s, r[1]+9*s, r[2]-13*s, r[3]-9*s, mode, [4]float32{1, 1, 1, 0.9}, 1)
	}
	clipAll(a.fbW, a.fbH)
}

func fmtTime(t float64) string {
	if t < 0 || math.IsNaN(t) || math.IsInf(t, 0) {
		t = 0
	}
	total := int(t + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	sec := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%d:%02d", m, sec)
}

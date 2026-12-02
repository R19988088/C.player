//go:build windows

// Windows 无边框窗口：去掉系统标题栏，但保留系统的拖拽、缩放、贴边分屏、
// 双击最大化等窗口行为（靠 WM_NCHITTEST 返回对应的 HT 码实现）。
// 三个窗口按钮由 UI 自绘，位于右上角。

package main

import (
	"syscall"
	"unsafe"

	"github.com/go-gl/glfw/v3.3/glfw"
	"golang.org/x/sys/windows"
)

const (
	WM_NCCALCSIZE    = 0x0083
	WM_NCHITTEST     = 0x0084
	WM_GETMINMAXINFO = 0x0024
	WM_NCACTIVATE    = 0x0086
	WM_ERASEBKGND    = 0x0014
	WM_SETCURSOR     = 0x0020
	WM_ENTERSIZEMOVE = 0x0231
	WM_EXITSIZEMOVE  = 0x0232
	GWL_STYLE        = ^uintptr(15) // -16
	GWL_WNDPROC      = ^uintptr(3)  // -4

	wsCaption          = 0x00C00000
	wsThickFrame       = 0x00040000
	wsSysMenu          = 0x00080000
	wsMinimizeBox      = 0x00020000
	wsMaximizeBox      = 0x00010000
	wsPopup            = 0x80000000
	wsOverlappedWindow = 0x00CF0000

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	HTCLIENT        = 1
	HTCAPTION       = 2
	HTLEFT          = 10
	HTRIGHT         = 11
	HTTOP           = 12
	HTTOPLEFT       = 13
	HTTOPRIGHT      = 14
	HTBOTTOM        = 15
	HTBOTTOMLEFT    = 16
	HTBOTTOMRIGHT   = 17
	HTTRANSPARENT   = ^uintptr(0) // -1，返回时会截断为 32 位
	WM_CONTEXTMENU  = 0x007B
	WM_SIZE         = 0x0005
	wmNCLButtonDown = 0x00A1
	htCaption       = 2
	WM_SIZING       = 0x0214

	WMSZ_LEFT        = 1
	WMSZ_RIGHT       = 2
	WMSZ_TOP         = 3
	WMSZ_TOPLEFT     = 4
	WMSZ_TOPRIGHT    = 5
	WMSZ_BOTTOM      = 6
	WMSZ_BOTTOMLEFT  = 7
	WMSZ_BOTTOMRIGHT = 8

	sizeMinimized      = 1
	sizeMaximized      = 2
	sizeRestored       = 0
	titleBarDragHeight = 34.0 // 顶部可拖拽带高度（内容区像素）
	winButtonsWidth    = 138.0
	winButtonsHeight   = 32.0
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")

	procGetWindowLongPtrW            = user32.NewProc("GetWindowLongPtrW")
	procGetWindowRectW               = user32.NewProc("GetWindowRect")
	procGetSystemMetrics             = user32.NewProc("GetSystemMetrics")
	procSetWindowLongPtrW            = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW              = user32.NewProc("CallWindowProcW")
	procGetClientRect                = user32.NewProc("GetClientRect")
	procScreenToClient               = user32.NewProc("ScreenToClient")
	procIsZoomed                     = user32.NewProc("IsZoomed")
	procMonitorFromWindow            = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW              = user32.NewProc("GetMonitorInfoW")
	procFindWindowW                  = user32.NewProc("FindWindowW")
	procSetWindowPos                 = user32.NewProc("SetWindowPos")
	procWindowFromPoint              = user32.NewProc("WindowFromPoint")
	procDwmSetWindowAttribute        = dwmapi.NewProc("DwmSetWindowAttribute")
	procSendMessageW                 = user32.NewProc("SendMessageW")
	procReleaseCapture               = user32.NewProc("ReleaseCapture")
	procDwmExtendFrameIntoClientArea = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
)

type winPoint struct{ X, Y int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }

// NCCALCSIZE_PARAMS 的前两项：客户区矩形与窗口矩形
type ncCalcSizeParams struct {
	Rgrc [2]winRect
}

type margins struct{ Left, Right, Top, Bottom int32 }

// sysFrameY 返回窗口上边框厚度（1px 细边 + 阴影预留的可缩放边框）
func sysFrameY() int {
	f, _, _ := procGetSystemMetrics.Call(33) // SM_CYFRAME
	p, _, _ := procGetSystemMetrics.Call(92) // SM_CXPADDEDBORDER
	return int(f) + int(p)
}

// currentAspect 返回当前视频显示比例，没有视频时返回 0。
func currentAspect() float64 {
	if aspectFn == nil {
		return 0
	}
	return aspectFn()
}

// applyAspect 在系统给出的候选矩形上按比例修正：拖哪条边就改另一条边，
// 对角锚定不动，手感跟系统自带的媒体播放器一致。
func applyAspect(edge uintptr, rc *winRect, ar float64) {
	if ar <= 0 {
		return
	}
	w := float64(rc.Right - rc.Left)
	h := float64(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		return
	}
	minW := 480.0
	minH := minW / ar

	switch edge {
	case WMSZ_LEFT, WMSZ_RIGHT:
		h = w / ar
		if h < minH {
			h = minH
			w = h * ar
			if edge == WMSZ_LEFT {
				rc.Left = rc.Right - int32(w)
			} else {
				rc.Right = rc.Left + int32(w)
			}
		}
		cy := float64(rc.Top+rc.Bottom) * 0.5
		rc.Top = int32(cy - h*0.5)
		rc.Bottom = int32(cy + h*0.5)
	case WMSZ_TOP, WMSZ_BOTTOM:
		w = h * ar
		if w < minW {
			w = minW
			h = w / ar
			if edge == WMSZ_TOP {
				rc.Top = rc.Bottom - int32(h)
			} else {
				rc.Bottom = rc.Top + int32(h)
			}
		}
		cx := float64(rc.Left+rc.Right) * 0.5
		rc.Left = int32(cx - w*0.5)
		rc.Right = int32(cx + w*0.5)
	case WMSZ_TOPLEFT, WMSZ_TOPRIGHT:
		h = w / ar
		if h < minH {
			h = minH
			w = h * ar
		}
		rc.Top = rc.Bottom - int32(h)
		if edge == WMSZ_TOPLEFT {
			rc.Left = rc.Right - int32(w)
		} else {
			rc.Right = rc.Left + int32(w)
		}
	case WMSZ_BOTTOMLEFT, WMSZ_BOTTOMRIGHT:
		h = w / ar
		if h < minH {
			h = minH
			w = h * ar
		}
		rc.Bottom = rc.Top + int32(h)
		if edge == WMSZ_BOTTOMLEFT {
			rc.Left = rc.Right - int32(w)
		} else {
			rc.Right = rc.Left + int32(w)
		}
	}
}

func isMaximizedWin(hwnd uintptr) bool {
	zoomed, _, _ := procIsZoomed.Call(hwnd)
	return zoomed != 0
}

// glfwSwapInterval 控制拖动期间是否等垂直回扫。
func glfwSwapInterval(n int) {
	glfw.SwapInterval(n)
}

// sizingBorder 返回系统缩放边框的像素宽度（与 Windows 自己判断的手感一致）
func sizingBorder() int {
	n := sysFrameY()
	if n <= 0 {
		n = 4
	}
	return n
}

// setRoundCorner 切换系统圆角：最大化时必须是直角，否则四角漏出桌面
func setRoundCorner(hwnd uintptr, round bool) {
	var pref int32
	if round {
		pref = 2 // DWMWCP_ROUND
	} else {
		pref = 1 // DWMWCP_DONOTROUND
	}
	procDwmSetWindowAttribute.Call(hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4)
}

type monitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

type minMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

var (
	winHWND  uintptr
	oldProc  uintptr
	winScale = 1.0 // 客户区像素 / 逻辑像素
)

func findHWND() uintptr {
	// 建窗时用了带进程号的唯一标题，避免抓到同名窗口
	title := mainWindowTitle()
	t, _ := syscall.UTF16PtrFromString(title)
	h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(t)))
	return h
}

// contextMenuHook 由 UI 安装：窗口过程收到 WM_CONTEXTMENU 时回调（屏幕坐标）。
var contextMenuHook func(x, y int32)

// winButtonHit 由 UI 安装：自绘窗口按钮的命中判定（物理像素，窗口内容区坐标）。
// 命中区必须和真正画出来的矩形一致，否则点按钮边缘会变成拖窗口。
var winButtonHit func(x, y float64) bool

func installWinButtonHit(f func(x, y float64) bool) { winButtonHit = f }

// cursorProbe 返回光标在内容区里的位置（物理像素）以及它是否悬在窗口上。
// 用 GetCursorPos 定位，再结合 GLFW 的 hover 状态：只要光标真的在内容区里，
// 就不算离开——避免窗口被别的窗口压住时控制栏突然消失。
func cursorProbe(win *glfw.Window) (float64, float64, bool) {
	if winHWND == 0 {
		return 0, 0, false
	}
	var pt winPoint
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return 0, 0, false
	}
	// WindowFromPoint(POINT)：POINT 按值传，两个 int32 打包进一个 64 位寄存器
	packed := uintptr(uint64(uint32(pt.X)) | uint64(uint32(pt.Y))<<32)
	top, _, _ := procWindowFromPoint.Call(packed)
	if ok, _, _ := procScreenToClient.Call(winHWND, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return 0, 0, false
	}
	var rc winRect
	procGetClientRect.Call(winHWND, uintptr(unsafe.Pointer(&rc)))
	if pt.X < 0 || pt.Y < 0 || pt.X >= rc.Right || pt.Y >= rc.Bottom {
		return 0, 0, false
	}
	if top == winHWND || win.GetAttrib(glfw.Hovered) != 0 {
		return float64(pt.X), float64(pt.Y), true
	}
	return 0, 0, false
}

// aspectFn 返回视频的显示比例；resizePaint 在窗口尺寸变化时立刻画一帧。
var (
	aspectFn    func() float64
	resizePaint func(w, h int32)
)

// installResizeHooks 让窗口在拖动时按视频比例改变尺寸，并且立刻出帧（不等松手）。
func installResizeHooks(ar func() float64, paint func(w, h int32)) {
	aspectFn = ar
	resizePaint = paint
}

// winHWNDOf 返回 GLFW 窗口的原生句柄（系统菜单需要）。
func winHWNDOf(win *glfw.Window) uintptr { return winHWND }

func setContextMenuHook(f func(x, y int32)) { contextMenuHook = f }

func setupWindow(win *glfw.Window) {
	winHWND = findHWND()
	if winHWND == 0 {
		return
	}
	// 无标题栏的无边框窗口：客户区铺满整窗，画面不留边框带
	var corner int32 = 2 // DWMWCP_ROUND：系统圆角
	procDwmSetWindowAttribute.Call(winHWND, 33, uintptr(unsafe.Pointer(&corner)), 4)
	var borderColor uint32 = 0xFFFFFFFF // DWMWA_COLOR_DEFAULT：由 DWM 画系统标准描边
	procDwmSetWindowAttribute.Call(winHWND, 34, uintptr(unsafe.Pointer(&borderColor)), 4)

	// 保留 WS_THICKFRAME 等真正的窗口样式：系统的缩放边框、边缘拉伸、
	// 贴边分屏、标准投影都来自它；WM_NCCALCSIZE 再把客户区撑满整窗，不出边框带。
	style, _, _ := procGetWindowLongPtrW.Call(winHWND, GWL_STYLE)
	style |= wsThickFrame | wsSysMenu | wsMinimizeBox | wsMaximizeBox
	procSetWindowLongPtrW.Call(winHWND, GWL_STYLE, style)
	procSetWindowPos.Call(winHWND, 0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)

	cb := syscall.NewCallback(wndProc)
	prev, _, _ := procSetWindowLongPtrW.Call(winHWND, GWL_WNDPROC, cb)
	oldProc = prev

	// 把标题改回正常值（此后的窗口查找不依赖它）
	win.SetTitle(appTitle)
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_NCCALCSIZE:
		if wParam != 0 {
			return 0 // 客户区 = 整个窗口
		}
	case WM_NCHITTEST:
		return hitTest(hwnd, lParam)
	case WM_SIZING:
		// 拖动边框/角时按视频比例算尺寸
		if ar := currentAspect(); ar > 0 && !isMaximizedWin(hwnd) {
			rc := (*winRect)(unsafe.Pointer(lParam))
			applyAspect(wParam, rc, ar)
			debugf("sizing edge=%d rect=%d,%d,%d,%d", wParam, rc.Left, rc.Top, rc.Right, rc.Bottom)
			return 1
		}
		return 0
	case WM_SIZE:
		// 拖动过程中系统会不停发 WM_SIZE：随手立刻画一帧，画面跟手，不用等松手
		ret, _, _ := procCallWindowProcW.Call(oldProc, hwnd, msg, wParam, lParam)
		if wParam == sizeMaximized || wParam == sizeRestored {
			setRoundCorner(hwnd, wParam == sizeRestored)
		}
		if wParam != sizeMinimized && resizePaint != nil {
			cw := int32(int16(lParam & 0xFFFF))
			ch := int32(int16((lParam >> 16) & 0xFFFF))
			if cw > 0 && ch > 0 {
				resizePaint(cw, ch)
			}
		}
		return ret
	case WM_ENTERSIZEMOVE:
		// 拖动期间关掉垂直同步，避免每帧等垂直回扫导致的迟滞
		glfwSwapInterval(0)
	case WM_EXITSIZEMOVE:
		glfwSwapInterval(1)
		setRoundCorner(hwnd, !isMaximizedWin(hwnd))
	case WM_CONTEXTMENU:
		// 系统标准的右键菜单入口
		if contextMenuHook != nil {
			x := int32(int16(lParam & 0xFFFF))
			y := int32(int16((lParam >> 16) & 0xFFFF))
			if x == -1 && y == -1 {
				var cur winPoint
				procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
				x, y = cur.X, cur.Y
			}
			contextMenuHook(x, y)
			return 0
		}
	case WM_GETMINMAXINFO:
		adjustMaxInfo(hwnd, lParam)
		return 0
	case WM_NCACTIVATE:
		return 1 // 不重绘非客户区，避免拖动时闪烁
	case WM_ERASEBKGND:
		return 1
	}
	ret, _, _ := procCallWindowProcW.Call(oldProc, hwnd, msg, wParam, lParam)
	return ret
}

func adjustMaxInfo(hwnd, lParam uintptr) {
	mmi := (*minMaxInfo)(unsafe.Pointer(lParam))
	mon, _, _ := procMonitorFromWindow.Call(hwnd, 2) // MONITOR_DEFAULTTONEAREST
	if mon == 0 {
		return
	}
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	wa := mi.Work
	ma := mi.Monitor
	mmi.PtMaxPosition.X = wa.Left - ma.Left
	mmi.PtMaxPosition.Y = wa.Top - ma.Top
	mmi.PtMaxSize.X = wa.Right - wa.Left
	mmi.PtMaxSize.Y = wa.Bottom - wa.Top
}

func hitTest(hwnd, lParam uintptr) uintptr {
	x := int32(int16(lParam & 0xFFFF))
	y := int32(int16((lParam >> 16) & 0xFFFF))
	pt := winPoint{x, y}
	procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))

	var rc winRect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	cw := float64(rc.Right)
	ch := float64(rc.Bottom)
	px, py := float64(pt.X), float64(pt.Y)

	zoomed, _, _ := procIsZoomed.Call(hwnd)
	if zoomed == 0 {
		// 系统的缩放边框：四边各一条窄带，四角给一块更大的方形热区，
		// 角比边好抓，和 Windows 自己的手感一致。
		edge := float64(sizingBorder())
		cz := edge
		if min := 16 * winScale; cz < min {
			cz = min
		}
		if cz > cw*0.25 {
			cz = cw * 0.25
		}
		if cz > ch*0.25 {
			cz = ch * 0.25
		}
		left := px < edge
		right := px > cw-edge
		top := py < edge
		bottom := py > ch-edge
		cl := px < cz
		cr := px > cw-cz
		ct := py < cz
		cbb := py > ch-cz
		switch {
		case ct && cl:
			return HTTOPLEFT
		case ct && cr:
			return HTTOPRIGHT
		case cbb && cl:
			return HTBOTTOMLEFT
		case cbb && cr:
			return HTBOTTOMRIGHT
		case left:
			return HTLEFT
		case right:
			return HTRIGHT
		case top:
			return HTTOP
		case bottom:
			return HTBOTTOM
		}
	}

	// 自绘的窗口按钮区域交给 GL 处理（命中区来自 UI 的真实矩形）
	hitBtn := false
	if winButtonHit != nil {
		hitBtn = winButtonHit(px, py)
	} else {
		hitBtn = px >= cw-winButtonsWidth*winScale && py <= winButtonsHeight*winScale
	}
	if hitBtn {
		return HTCLIENT
	}

	// 顶部一条带子用于拖拽窗口（双击最大化 / 拖到屏幕边缘分屏由系统处理）
	if py < titleBarDragHeight*winScale {
		return HTCAPTION
	}
	return HTCLIENT
}

// startWindowDrag 把当前左键拖动交给系统窗口管理器：和拖标题栏完全一样，
// 贴边分屏、双屏来回都走系统自己的逻辑。
func startWindowDrag() {
	if winHWND == 0 {
		return
	}
	procReleaseCapture.Call()
	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	lp := uintptr(uint32(uint16(pt.X))) | uintptr(uint32(uint16(pt.Y)))<<16
	procSendMessageW.Call(winHWND, wmNCLButtonDown, htCaption, lp)
}

func toggleMaximize(win *glfw.Window) {
	if winHWND == 0 {
		return
	}
	if zoomed, _, _ := procIsZoomed.Call(winHWND); zoomed != 0 {
		win.Restore()
	} else {
		win.Maximize()
	}
}

func isMaximized(win *glfw.Window) bool {
	if winHWND == 0 {
		return false
	}
	zoomed, _, _ := procIsZoomed.Call(winHWND)
	return zoomed != 0
}

// Windows 的三个窗口按钮由 UI 自绘在右上角
func drawsWindowButtons() bool { return true }

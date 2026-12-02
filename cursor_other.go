//go:build !windows

// 非 Windows 平台的光标探针：GLFW 自己维护 hover 状态与坐标，
// 这里只做坐标换算和边界校验，行为与 Windows 版保持一致。

package main

import "github.com/go-gl/glfw/v3.3/glfw"

// installWinButtonHit 只对 Windows 的自绘窗口按钮有意义。
func installWinButtonHit(f func(x, y float64) bool) {}

// cursorProbe 返回光标在内容区里的位置（帧缓冲像素）以及它是否悬在窗口上。
func cursorProbe(win *glfw.Window) (float64, float64, bool) {
	if win.GetAttrib(glfw.Hovered) == 0 {
		return 0, 0, false
	}
	x, y := win.GetCursorPos()
	fx, fy := cursorToFB(win, x, y)
	w, h := win.GetFramebufferSize()
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	if fx < 0 || fy < 0 || fx >= float64(w) || fy >= float64(h) {
		return 0, 0, false
	}
	return fx, fy, true
}

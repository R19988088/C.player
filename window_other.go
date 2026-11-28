//go:build !windows && !darwin

// Linux/其它平台：GLFW 的 Decorated=false 即可得到无边框窗口，
// 部分 Linux 桌面环境（GNOME）会自动绘制阴影与缩放边角。

package main

import "github.com/go-gl/glfw/v3.3/glfw"

// winHWNDOf 返回原生窗口句柄（系统菜单用；此平台暂未接入）。
func winHWNDOf(win *glfw.Window) uintptr { return 0 }

func setupWindow(win *glfw.Window) {
	win.SetTitle(appTitle)
}

func toggleMaximize(win *glfw.Window) {
	if win.GetAttrib(glfw.Maximized) == glfw.True {
		win.Restore()
	} else {
		win.Maximize()
	}
}

func isMaximized(win *glfw.Window) bool {
	return win.GetAttrib(glfw.Maximized) == glfw.True
}

func drawsWindowButtons() bool { return true }

func startWindowDrag() {}

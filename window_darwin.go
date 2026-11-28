//go:build darwin

// macOS 无边框窗口：使用 AppKit 的“全尺寸内容视图 + 透明标题栏”，
// 这样红/黄/绿三个按钮仍由系统绘制并留在左上角（符合 macOS 规则），
// 而窗口的其余部分是自绘内容。

package main

/*
#cgo LDFLAGS: -framework Cocoa -lobjc
void glassSetupFrameless(void *nsWindow);
*/
import "C"

// winHWNDOf 返回原生窗口句柄（系统菜单用；此平台暂未接入）。
func winHWNDOf(win *glfw.Window) uintptr { return 0 }

import (
	"unsafe"

	"github.com/go-gl/glfw/v3.3/glfw"
)

func setupWindow(win *glfw.Window) {
	ns := win.GetCocoaWindow()
	if ns != nil {
		C.glassSetupFrameless(unsafe.Pointer(ns))
	}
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

// macOS 的窗口按钮由系统绘制（红绿灯在左），UI 不再自绘
func drawsWindowButtons() bool { return false }

func startWindowDrag() {}

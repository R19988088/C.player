//go:build darwin

package main

// macOS：右键用 AppKit 的 NSMenu（系统自己的菜单材质与模糊），
// 和 Windows 的 Win32 弹出菜单各自是各自平台的原生样式。

/*
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
int glassShowMenu(const char **labels, const int *flags, int count);
*/
import "C"

import "unsafe"

func installContextMenu(a *App) { menuApply = a.applyItem }

func installResizeHooks(ar func() float64, paint func(w, h int32)) {}

var menuApply func(menuItem)

// platformContextMenu 在鼠标位置弹出原生菜单，返回被选中的条目下标。
func platformContextMenu(hwnd uintptr, items []menuItem) int {
	if len(items) == 0 {
		return -1
	}
	labels := make([]*C.char, len(items))
	flags := make([]C.int, len(items))
	for i, it := range items {
		labels[i] = C.CString(it.label)
		switch {
		case it.header:
			flags[i] = 2
		case it.checked:
			flags[i] = 1
		}
	}
	defer func() {
		for _, s := range labels {
			C.free(unsafe.Pointer(s))
		}
	}()
	n := C.glassShowMenu(&labels[0], (*C.int)(unsafe.Pointer(&flags[0])), C.int(len(items)))
	if n < 0 || int(n) >= len(items) {
		return -1
	}
	return int(n)
}

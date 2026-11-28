//go:build windows

package main

// 右键菜单用系统标准菜单：CreatePopupMenu + TrackPopupMenu，
// 在窗口过程的 WM_CONTEXTMENU 里弹出，位置、样式、动画都由 Windows 决定。

import (
	"syscall"
	"unsafe"
)

var (
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForegroundWin = user32.NewProc("SetForegroundWindow")
	procPostMessageW     = user32.NewProc("PostMessageW")
)

const (
	mfString      = 0x0000
	mfSeparator   = 0x0800
	mfChecked     = 0x0008
	mfGrayed      = 0x0001
	mfDisabled    = 0x0002
	tpmRightBtn   = 0x0002
	tpmReturnCmd  = 0x0100
	wmContextMenu = 0x007B
	wmNull        = 0x0000
)

var (
	pendingMenuItems []menuItem
	menuApply        func(menuItem)
)

// installContextMenu 把菜单回调挂到窗口过程上。
func installContextMenu(a *App) {
	menuApply = a.applyItem
	setContextMenuHook(handleContextMenu)
}

// platformContextMenu 记下本次右键的条目，然后让消息循环去弹菜单（菜单是阻塞的，
// 所以不能在鼠标回调里直接弹）。
func platformContextMenu(hwnd uintptr, items []menuItem) int {
	pendingMenuItems = items
	if hwnd == 0 {
		return -1
	}
	var cur winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
	lp := uintptr(uint32(uint16(cur.X))) | uintptr(uint32(uint16(cur.Y)))<<16
	procPostMessageW.Call(hwnd, wmContextMenu, hwnd, lp)
	return -1
}

// handleContextMenu 弹系统菜单（Win32 原生弹出菜单），返回选中的条目。
func handleContextMenu(x, y int32) {
	items := pendingMenuItems
	pendingMenuItems = nil
	if len(items) == 0 {
		return
	}
	if idx := showNativeMenu(winHWND, x, y, items); idx >= 0 && idx < len(items) && menuApply != nil {
		menuApply(items[idx])
	}
}

// showNativeMenu 在屏幕坐标 (sx, sy) 处弹出系统菜单，返回被点中的条目下标（取消返回 -1）。
func showNativeMenu(hwnd uintptr, sx, sy int32, items []menuItem) int {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return -1
	}
	defer procDestroyMenu.Call(menu)

	first := true
	for i, it := range items {
		if it.header {
			if !first {
				procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			}
			first = false
			procAppendMenuW.Call(menu, mfString|mfGrayed|mfDisabled, 0, ptrUTF16(it.label))
			continue
		}
		first = false
		flags := uintptr(mfString)
		if it.checked {
			flags |= mfChecked
		}
		procAppendMenuW.Call(menu, flags, uintptr(i+1), ptrUTF16(it.label))
	}

	procSetForegroundWin.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu,
		tpmReturnCmd|tpmRightBtn, uintptr(sx), uintptr(sy), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
	if cmd == 0 {
		return -1
	}
	return int(cmd) - 1
}

func ptrUTF16(s string) uintptr {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return 0
	}
	return uintptr(unsafe.Pointer(p))
}

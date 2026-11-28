//go:build !windows && !darwin

package main

// 其它平台暂时没有系统菜单入口。
func installContextMenu(a *App) {}

func platformContextMenu(hwnd uintptr, items []menuItem) int { return -1 }

func installResizeHooks(ar func() float64, paint func(w, h int32)) {}

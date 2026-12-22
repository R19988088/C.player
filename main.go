package main

// 入口：GLFW 无边框窗口 + OpenGL 3.3 Core + libmpv 渲染上下文。

import (
	"fmt"
	"os"
	"runtime"
	"time"

	gl "github.com/go-gl/gl/v3.3-core/gl"
	"github.com/go-gl/glfw/v3.3/glfw"
)

const appTitle = "Glass Player"

// mainWindowTitle 用带进程号的唯一标题建窗，方便在 Win32 侧找回 HWND。
func mainWindowTitle() string { return fmt.Sprintf("GlassPlayer#%d", os.Getpid()) }

func fatal(v ...interface{}) {
	fmt.Fprintln(os.Stderr, append([]interface{}{"错误: "}, v...)...)
	os.Exit(1)
}

func main() {
	runtime.LockOSThread()

	if err := glfw.Init(); err != nil {
		fatal("glfw 初始化失败:", err)
	}
	defer glfw.Terminate()

	if runtime.GOOS == "windows" {
		glfw.WindowHint(glfw.Decorated, glfw.False) // Windows 无标题栏
	} // macOS 保留原生窗口框：由 AppKit 画系统圆角、描边、投影和红绿灯
	glfw.WindowHint(glfw.ContextVersionMajor, 3)
	glfw.WindowHint(glfw.ContextVersionMinor, 3)
	glfw.WindowHint(glfw.OpenGLProfile, glfw.OpenGLCoreProfile)
	glfw.WindowHint(glfw.OpenGLForwardCompatible, glfw.True)
	glfw.WindowHint(glfw.Samples, 0)
	glfw.WindowHint(glfw.ScaleToMonitor, glfw.True)

	win, err := glfw.CreateWindow(1280, 720, mainWindowTitle(), nil, nil)
	if err != nil {
		fatal("创建窗口失败:", err)
	}
	win.MakeContextCurrent()
	glfw.SwapInterval(1)

	if err := gl.Init(); err != nil {
		fatal("OpenGL 初始化失败:", err)
	}
	if os.Getenv("GLASSPLAYER_DEBUG") != "" {
		fmt.Fprintln(os.Stderr, "GL:", gl.GoStr(gl.GetString(gl.VERSION)), "|", gl.GoStr(gl.GetString(gl.RENDERER)))
	}

	debugf("stage: window created")
	setupWindow(win)
	debugf("stage: frameless ok")

	player, err := NewPlayer()
	if err != nil {
		fatal(err)
	}
	defer player.Close()

	debugf("stage: player ok")
	app, err := NewApp(win, player)
	if err != nil {
		fatal(err)
	}

	debugf("stage: app ok")
	win.SetCursorPosCallback(func(w *glfw.Window, x, y float64) { app.OnCursor(x, y) })
	win.SetCursorEnterCallback(func(w *glfw.Window, entered bool) { app.OnCursorEnter(entered) })
	win.SetMouseButtonCallback(func(w *glfw.Window, b glfw.MouseButton, a glfw.Action, m glfw.ModifierKey) {
		app.OnMouseButton(b, a)
	})
	win.SetKeyCallback(func(w *glfw.Window, k glfw.Key, s int, a glfw.Action, m glfw.ModifierKey) {
		app.OnKey(k, a, m)
	})
	win.SetDropCallback(func(w *glfw.Window, names []string) {
		if len(names) > 0 {
			app.OpenFile(names[0])
		}
	})
	win.SetFocusCallback(func(w *glfw.Window, focused bool) {})

	if len(os.Args) > 1 {
		app.OpenFile(os.Args[1])
	}

	last := time.Now()
	debugf("stage: loop start")
	nf := 0
	for !win.ShouldClose() {
		if nf < 4 {
			debugf("poll %d", nf)
		}
		glfw.PollEvents()
		if nf < 4 {
			debugf("poll done %d", nf)
		}
		now := time.Now()
		dt := float32(now.Sub(last).Seconds())
		if dt > 0.1 {
			dt = 0.1
		}
		last = now
		if nf < 4 {
			debugf("frame %d", nf)
		}
		app.Frame(now, dt)
		if nf < 4 {
			debugf("frame done %d", nf)
			nf++
		}
		win.SwapBuffers()
	}
	app.savePosition()
}

var debugOut *os.File

func debugf(format string, a ...interface{}) {
	env := os.Getenv("GLASSPLAYER_DEBUG")
	if env == "" {
		return
	}
	w := os.Stderr
	if len(env) > 4 && env[len(env)-4:] == ".log" {
		if debugOut == nil {
			debugOut, _ = os.OpenFile(env, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		}
		if debugOut != nil {
			w = debugOut
		}
	}
	if len(a) == 0 {
		fmt.Fprintln(w, format)
	} else {
		fmt.Fprintf(w, format+"\n", a...)
	}
}

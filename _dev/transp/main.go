package main

import (
	"fmt"
	"runtime"
	"time"

	"github.com/go-gl/gl/v3.3-core/gl"
	"github.com/go-gl/glfw/v3.3/glfw"
)

func init() { runtime.LockOSThread() }

func main() {
	if err := glfw.Init(); err != nil {
		fmt.Println("glfw init:", err)
		return
	}
	glfw.WindowHint(glfw.Decorated, glfw.False)
	glfw.WindowHint(glfw.TransparentFramebuffer, glfw.True)
	glfw.WindowHint(glfw.ContextVersionMajor, 3)
	glfw.WindowHint(glfw.ContextVersionMinor, 3)
	glfw.WindowHint(glfw.OpenGLProfile, glfw.OpenGLCoreProfile)
	glfw.WindowHint(glfw.OpenGLForwardCompatible, glfw.True)
	glfw.WindowHint(glfw.Samples, 0)
	w, err := glfw.CreateWindow(600, 400, "transp-test", nil, nil)
	if err != nil {
		fmt.Println("create:", err)
		return
	}
	w.MakeContextCurrent()
	if err := gl.Init(); err != nil {
		fmt.Println("gl init:", err)
		return
	}
	sw, sh := w.GetFramebufferSize()
	fmt.Println("fb:", sw, sh)
	for i := 0; i < 90; i++ {
		gl.ClearColor(0, 0, 0, 0)
		gl.Clear(gl.COLOR_BUFFER_BIT)
		w.SwapBuffers()
		glfw.PollEvents()
		time.Sleep(16 * time.Millisecond)
	}
	w.Destroy()
	glfw.Terminate()
}

//go:build windows

// GL 函数地址加载器：先查 opengl32.dll 导出表，再退回 wglGetProcAddress。
// mpv 的渲染上下文也复用这个入口。

#include <windows.h>
#include <stdio.h>

typedef void (*GLProcPtr)(void);

static GLProcPtr glassCore(const char *name) {
    static HMODULE mod = NULL;
    if (!mod) mod = LoadLibraryA("opengl32.dll");
    if (!mod) return NULL;
    return (GLProcPtr)GetProcAddress((HINSTANCE)mod, name);
}

void *glassGetProcAddress(const char *name) {
    GLProcPtr p = glassCore(name);
    if (p) return (void *)p;

    typedef GLProcPtr (WINAPI *WGLGETPROC)(const char *);
    static WGLGETPROC wglGetProcAddress = NULL;
    if (!wglGetProcAddress)
        wglGetProcAddress = (WGLGETPROC)GetProcAddress(LoadLibraryA("opengl32.dll"), "wglGetProcAddress");
    if (wglGetProcAddress) {
        p = wglGetProcAddress(name);
        // 部分驱动对不支持的函数返回 1/2/3/-1 这类哨兵值，必须当失败处理
        if ((void *)p != NULL && (void *)p != (void *)1 && (void *)p != (void *)2 &&
            (void *)p != (void *)3 && (void *)p != (void *)-1) {
            return (void *)p;
        }
    }
    if (getenv("GLASSPLAYER_DEBUG")) { fprintf(stderr, "[glproc] 缺失 %s\n", name); fflush(stderr); }
    return NULL;
}

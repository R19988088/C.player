//go:build darwin

// 通过 Objective-C 运行时（只用到 C 调用，避免引入 .m 文件）设置 NSWindow：
// 全尺寸内容视图 + 透明标题栏 + 隐藏标题文字 + 透明背景。
// 标准 window 按钮（红黄绿）保持可见并位于左侧，即 macOS 的原生行为。

#include <objc/objc.h>
#include <objc/runtime.h>
#include <objc/message.h>

#define NS_WINDOW_STYLE_MASK_FULL_SIZE_CONTENT_VIEW (1UL << 15)
#define NS_WINDOW_TITLE_VISIBILITY_HIDDEN 1

void glassSetupFrameless(void *nsWindow) {
    if (!nsWindow) return;
    id win = (id)nsWindow;

    unsigned long (*msgUL)(id, SEL) = (void *)objc_msgSend;
    unsigned long (*msgSetUL)(id, SEL, unsigned long) = (void *)objc_msgSend;
    void (*msgSetBool)(id, SEL, BOOL) = (void *)objc_msgSend;
    void (*msgSetLong)(id, SEL, long) = (void *)objc_msgSend;
    void (*msgSetId)(id, SEL, id) = (void *)objc_msgSend;
    id (*msgId)(id, SEL) = (void *)objc_msgSend;

    unsigned long mask = msgUL(win, sel_registerName("styleMask"));
    msgSetUL(win, sel_registerName("setStyleMask:"),
             mask | NS_WINDOW_STYLE_MASK_FULL_SIZE_CONTENT_VIEW);

    msgSetBool(win, sel_registerName("setTitlebarAppearsTransparent:"), YES);
    msgSetLong(win, sel_registerName("setTitleVisibility:"), NS_WINDOW_TITLE_VISIBILITY_HIDDEN);
    msgSetBool(win, sel_registerName("setMovableByWindowBackground:"), YES);
    msgSetBool(win, sel_registerName("setOpaque:"), NO);

    id clearColor = msgId((id)objc_getClass("NSColor"), sel_registerName("clearColor"));
    msgSetId(win, sel_registerName("setBackgroundColor:"), clearColor);
}

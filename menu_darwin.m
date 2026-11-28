//go:build darwin

#import <Cocoa/Cocoa.h>

// macOS 的右键菜单：真正的 NSMenu（系统自己的模糊/材质、圆角、声效、勾选样式）。
// labels 为条目文字，flags: 0 普通 / 1 已勾选 / 2 分组标题（灰掉不可点）。
// 返回被选中的条目下标，取消返回 -1。

static NSInteger gGlassMenuSelected = -1;

@interface GlassMenuTarget : NSObject
@end

@implementation GlassMenuTarget
- (void)pick:(NSMenuItem *)item {
    gGlassMenuSelected = [item tag];
}
@end

static GlassMenuTarget *gGlassMenuTarget = nil;

int glassShowMenu(const char **labels, const int *flags, int count) {
    if (count <= 0) return -1;
    @autoreleasepool {
        if (gGlassMenuTarget == nil) gGlassMenuTarget = [[GlassMenuTarget alloc] init];

        NSMenu *menu = [[NSMenu alloc] initWithTitle:@""];
        [menu setAutoenablesItems:NO];

        BOOL seenItem = NO;
        for (int i = 0; i < count; i++) {
            NSString *title = [NSString stringWithUTF8String:labels[i]];
            if (flags[i] == 2) {
                if (seenItem) [menu addItem:[NSMenuItem separatorItem]];
                NSMenuItem *head = [[NSMenuItem alloc] initWithTitle:title action:nil keyEquivalent:@""];
                [head setEnabled:NO];
                [menu addItem:head];
                continue;
            }
            seenItem = YES;
            NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:title action:nil keyEquivalent:@""];
            [it setTag:i];
            [it setState:(flags[i] == 1) ? NSControlStateValueOn : NSControlStateValueOff];
            [it setTarget:gGlassMenuTarget];
            [it setAction:@selector(pick:)];
            [menu addItem:it];
        }

        NSWindow *win = [NSApp keyWindow] ?: [NSApp mainWindow];
        if (win == nil) return -1;
        NSView *view = [win contentView];
        if (view == nil) return -1;

        NSPoint p = [view convertPoint:[NSEvent mouseLocation] fromView:nil];
        gGlassMenuSelected = -1;
        [menu popUpMenuPositioningItem:nil atLocation:p inView:view];

        return (int)gGlassMenuSelected;
    }
}

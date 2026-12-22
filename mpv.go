package main

// libmpv 的 cgo 绑定。
//
// 用 libmpv 的意义：解码、HDR 色调映射、色彩管理、字幕（libass）全部交给
// mpv/FFmpeg，本播放器只负责把 mpv 渲染出来的画面作为纹理，再在上面画
// 自绘 UI。这样"支持常见所有视频编码"才有实际保证。

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#include <mpv/client.h>
#include <mpv/render_gl.h>
#include <stdlib.h>
#include <string.h>

extern void *glassGetProcAddress(const char *name);
extern void glassUpdateNotify(void);

static void glassUpdateCb(void *ctx) { (void)ctx; glassUpdateNotify(); }

static void glassSetUpdateCb(mpv_render_context *rc) {
    mpv_render_context_set_update_callback(rc, glassUpdateCb, NULL);
}

static void glassClearUpdateCb(mpv_render_context *rc) {
    mpv_render_context_set_update_callback(rc, NULL, NULL);
}

static void *glassGLProc(void *ctx, const char *name) { (void)ctx; return glassGetProcAddress(name); }

static int glassRenderInit(mpv_render_context **rc, mpv_handle *h) {
    mpv_opengl_init_params gl = { glassGLProc, NULL };
    int advanced = 0;
    mpv_render_param params[] = {
        { MPV_RENDER_PARAM_API_TYPE,          (void *)MPV_RENDER_API_TYPE_OPENGL },
        { MPV_RENDER_PARAM_OPENGL_INIT_PARAMS,(void *)&gl },
        { MPV_RENDER_PARAM_ADVANCED_CONTROL,  (void *)&advanced },
        { MPV_RENDER_PARAM_INVALID,           NULL },
    };
    return mpv_render_context_create(rc, h, params);
}

static unsigned int glassRenderUpdate(mpv_render_context *rc) {
    return mpv_render_context_update(rc);
}

static int glassRenderFrame(mpv_render_context *rc, unsigned int fbo, int w, int h) {
    mpv_opengl_fbo fo = { (int)fbo, w, h, 0 };
    int flip = 1;
    mpv_render_param params[] = {
        { MPV_RENDER_PARAM_OPENGL_FBO, (void *)&fo },
        { MPV_RENDER_PARAM_FLIP_Y,     (void *)&flip },
        { MPV_RENDER_PARAM_INVALID,    NULL },
    };
    return mpv_render_context_render(rc, params);
}

static void glassReportSwap(mpv_render_context *rc) {
    mpv_render_param p[] = { { MPV_RENDER_PARAM_INVALID, NULL } };
    mpv_render_context_report_swap(rc);
}

static int glassLoadFile(mpv_handle *h, const char *path) {
    const char *args[] = { "loadfile", path, NULL };
    return mpv_command(h, args);
}

static double glassGetDouble(mpv_handle *h, const char *name) {
    double v = 0.0;
    if (mpv_get_property(h, name, MPV_FORMAT_DOUBLE, &v) < 0) return -1.0;
    return v;
}

static long long glassGetInt(mpv_handle *h, const char *name) {
    int64_t v = 0;
    if (mpv_get_property(h, name, MPV_FORMAT_INT64, &v) < 0) return -1;
    return (long long)v;
}

static int glassGetFlag(mpv_handle *h, const char *name) {
    int v = 0;
    if (mpv_get_property(h, name, MPV_FORMAT_FLAG, &v) < 0) return -1;
    return v;
}

static char *glassGetString(mpv_handle *h, const char *name) {
    return mpv_get_property_string(h, name);   // 需 mpv_free
}

static const char *glassError(mpv_error e) { return mpv_error_string(e); }
*/
import "C"

import (
	"fmt"
	"os"
	"sync/atomic"
	"unsafe"
)

type Track struct {
	ID       int64
	Kind     string // "audio" / "sub" / "video"
	Title    string
	Lang     string
	Codec    string
	Selected bool
	External bool
}

type Player struct {
	ctx *C.mpv_handle
	rc  *C.mpv_render_context

	dirty    int32 // 有新的视频帧
	hasImage int32 // 至少渲染过一帧

	loaded   int32
	quit     int32
	duration float64

	fileLoaded chan struct{}
}

func cstr(s string) (*C.char, func()) {
	p := C.CString(s)
	return p, func() { C.free(unsafe.Pointer(p)) }
}

// NewPlayer 创建 mpv 实例并按播放器需求配置：gpu-next 渲染、HDR→SDR 色调映射、
// 自动加载同名字幕/音轨。
func NewPlayer() (*Player, error) {
	p := &Player{fileLoaded: make(chan struct{}, 1)}
	p.ctx = C.mpv_create()
	if p.ctx == nil {
		return nil, errStr("mpv_create 失败")
	}

	opts := map[string]string{
		// —— 渲染与 HDR ——
		"vo":                   "libmpv",

		"tone-mapping":         "spline",     // HDR→SDR 的高质量滚降曲线
		"hdr-compute-peak":     "yes",        // 逐帧分析亮度峰值，避免过曝/发灰
		"target-peak":          "auto",
		"gamut-mapping-mode":   "perceptual", // 广色域映射到 sRGB 观感
		"dither-depth":         "auto",
		"icc-profile-auto":     "yes",
		// —— 字幕与音轨 ——
		"sub-auto":             "fuzzy", // 自动加载同名字幕、语言后缀字幕
		"audio-file-auto":      "fuzzy", // 自动加载同名外挂音轨
		"sub-fix-timing":       "yes",
		"embeddedfonts":        "yes",
		// —— 交互交给播放器自己 ——
		"input-default-bindings": "no",
		"input-vo-keyboard":      "no",
		"osc":                    "no",
		"osd-level":              "0",
		// —— 播放行为 ——
		"keep-open":            "yes",
		"hwdec":                "auto-safe",
		"cache":                "yes",
		"demuxer-max-bytes":    "256MiB",
		"demuxer-readahead-secs": "20",
		"volume-max":           "100",
		"idle":                 "yes",
	}
	for k, v := range opts {
		name, freeN := cstr(k)
		val, freeV := cstr(v)
		C.mpv_set_option_string(p.ctx, name, val)
		freeV()
		freeN()
	}

	if err := C.mpv_initialize(p.ctx); err != 0 {
		return nil, errStr("mpv_initialize: " + C.GoString(C.glassError(C.mpv_error(err))))
	}

	if err := C.glassRenderInit(&p.rc, p.ctx); err != 0 {
		return nil, errStr("渲染上下文创建失败: " + C.GoString(C.glassError(C.mpv_error(err))))
	}
	C.glassSetUpdateCb(p.rc)

	go p.eventLoop()
	if os.Getenv("GLASSPLAYER_DEBUG") != "" {
		lvl, freeL := cstr("debug")
		C.mpv_request_log_messages(p.ctx, lvl)
		freeL()
	}
	return p, nil
}

func (p *Player) eventLoop() {
	for atomic.LoadInt32(&p.quit) == 0 {
		ev := C.mpv_wait_event(p.ctx, 0.05)
		if ev == nil {
			continue
		}
		switch ev.event_id {
		case C.MPV_EVENT_LOG_MESSAGE:
			if msg := (*C.mpv_event_log_message)(unsafe.Pointer(ev.data)); msg != nil {
				fmt.Fprintf(os.Stderr, "[mpv/%s] %s", C.GoString(msg.prefix), C.GoString(msg.text))
			}
		case C.MPV_EVENT_FILE_LOADED:
			atomic.StoreInt32(&p.loaded, 1)
			select {
			case p.fileLoaded <- struct{}{}:
			default:
			}
		case C.MPV_EVENT_SHUTDOWN:
			return
		}
	}
}

func (p *Player) Load(path string) {
	cpath, free := cstr(path)
	defer free()
	C.glassLoadFile(p.ctx, cpath)
}

// RenderFrame 让 mpv 把当前帧渲染进给定 FBO，返回是否渲染成功。
func (p *Player) RenderFrame(fbo uint32, w, h int32) bool {
	if p.rc == nil {
		return false
	}
	C.glassRenderUpdate(p.rc)
	if ret := C.glassRenderFrame(p.rc, C.uint(fbo), C.int(w), C.int(h)); ret != 0 {
		return false
	}
	C.glassReportSwap(p.rc)
	atomic.StoreInt32(&p.hasImage, 1)
	atomic.StoreInt32(&p.dirty, 0)
	return true
}

func (p *Player) getF(name string) float64 {
	n, free := cstr(name)
	defer free()
	return float64(C.glassGetDouble(p.ctx, n))
}

func (p *Player) getI(name string) int64 {
	n, free := cstr(name)
	defer free()
	return int64(C.glassGetInt(p.ctx, n))
}

func (p *Player) getB(name string) bool {
	n, free := cstr(name)
	defer free()
	return C.glassGetFlag(p.ctx, n) == 1
}

func (p *Player) getS(name string) string {
	n, free := cstr(name)
	defer free()
	cs := C.glassGetString(p.ctx, n)
	if cs == nil {
		return ""
	}
	defer C.mpv_free(unsafe.Pointer(cs))
	return C.GoString(cs)
}

func (p *Player) TimePos() float64  { return p.getF("time-pos") }
func (p *Player) Duration() float64 { return p.getF("duration") }
func (p *Player) Paused() bool      { return p.getB("pause") }
func (p *Player) Ended() bool       { return p.getB("eof-reached") }

// FrameRate 视频帧率，未知时返回 0。
func (p *Player) FrameRate() float64 {
	if f := p.getF("container-fps"); f > 0 {
		return f
	}
	return p.getF("estimated-vf-fps")
}

// Height 返回视频的原始像素高度（用于决定窗口大小），未知时返回 0。
func (p *Player) Height() float64 {
	if h := p.getF("video-params/h"); h > 0 {
		return h
	}
	return p.getF("height")
}

// Aspect 返回视频的实际显示比例（已考虑旋转与像素宽高比），未知时返回 0。
func (p *Player) Aspect() float64 {
	if ar := p.getF("video-params/aspect"); ar > 0 {
		return ar
	}
	return p.getF("video-out-params/aspect")
}

func (p *Player) TogglePause() { p.setS("pause", map[bool]string{true: "yes", false: "no"}[!p.Paused()]) }

// SetPaused 直接设定暂停状态（逐帧时先停下来再算上一帧）。
func (p *Player) setS(name, val string) {
	n, freeN := cstr(name)
	v, freeV := cstr(val)
	defer freeV()
	defer freeN()
	C.mpv_set_property_string(p.ctx, n, v)
}

// SeekAbsolute 精确跳转到 t 秒（走 mpv 命令，避免写只读属性）。
func (p *Player) SeekAbsolute(t float64) {
	c, free := cstr("seek " + ftoa(t) + " absolute exact")
	defer free()
	C.mpv_command_string(p.ctx, c)
}

// StepFrame 逐帧：dir > 0 走下一帧，dir < 0 退回上一帧。
// 先确保停在暂停态：播放中解码器一直往前跑，「上一帧」根本没有落点。
func (p *Player) StepFrame(dir int) {
	if dir < 0 {
		p.StepBackSeek()
		return
	}
	p.setS("pause", "yes")
	c, free := cstr("frame-step")
	defer free()
	C.mpv_command_string(p.ctx, c)
}

// StepBackSeek 退回一帧：精确 seek 到「当前帧再往前一点」，让解码器落到上一帧。
// mpv 自带的 frame-back-step 走 VERY_EXACT：demuxer 要多回退 0.5 秒、而且禁止丢帧，
// 一按就是几百毫秒。这里用普通 exact seek：允许解码器把目标之前的帧丢掉，快一档。
func (p *Player) StepBackSeek() {
	pos := p.TimePos()
	if pos <= 0 {
		return
	}
	fps := p.FrameRate()
	if fps <= 0 {
		fps = 30
	}
	p.setS("pause", "yes")
	back := 1.2 / fps // 略多退一点，确保落点是上一帧而不是当前帧
	if pos <= back {
		p.SeekAbsolute(0)
		return
	}
	p.SeekAbsolute(pos - back)
}

// SeekRelative 相对跳转（秒）。
func (p *Player) SeekRelative(d float64) {
	cmd := "seek " + ftoa(d)
	c, free := cstr(cmd)
	defer free()
	C.mpv_command_string(p.ctx, c)
}

func (p *Player) SetVolume(v float64) { p.setS("volume", ftoa(v)) }

// SetSpeed 设置播放速度（1 = 原速）。
func (p *Player) SetSpeed(v float64) { p.setS("speed", ftoa(v)) }

// HasVideo 当前文件是否有真正的视频轨（专辑封面不算视频）。
func (p *Player) HasVideo() bool {
	n := int(p.getI("track-list/count"))
	for i := 0; i < n; i++ {
		if p.getS(itoa("track-list/", i, "/type")) == "video" && !p.getB(itoa("track-list/", i, "/albumart")) {
			return true
		}
	}
	return false
}

// IsAudioOnly 当前文件是否只有音频（没有任何真正的视频轨）。
func (p *Player) IsAudioOnly() bool {
	n := int(p.getI("track-list/count"))
	if n <= 0 {
		return false
	}
	hasAudio := false
	for i := 0; i < n; i++ {
		switch p.getS(itoa("track-list/", i, "/type")) {
		case "video":
			if !p.getB(itoa("track-list/", i, "/albumart")) {
				return false
			}
		case "audio":
			hasAudio = true
		}
	}
	return hasAudio
}

// Tracks 列出音轨与字幕轨。
func (p *Player) Tracks() []Track {
	n := int(p.getI("track-list/count"))
	var out []Track
	for i := 0; i < n; i++ {
		kind := p.getS(itoa("track-list/", i, "/type"))
		if kind == "video" {
			continue
		}
		tr := Track{
			ID:       p.getI(itoa("track-list/", i, "/id")),
			Kind:     kind,
			Title:    p.getS(itoa("track-list/", i, "/title")),
			Lang:     p.getS(itoa("track-list/", i, "/lang")),
			Codec:    p.getS(itoa("track-list/", i, "/codec")),
			Selected: p.getB(itoa("track-list/", i, "/selected")),
			External: p.getB(itoa("track-list/", i, "/external")),
		}
		out = append(out, tr)
	}
	return out
}

func (p *Player) SelectAudio(id int64) { p.setS("aid", itoa64(id)) }
func (p *Player) SelectSub(id int64)   { p.setS("sid", itoa64(id)) }
func (p *Player) DisableSub()          { p.setS("sid", "no") }
func (p *Player) Muted() bool          { return p.getB("mute") }
func (p *Player) ToggleMute()          { p.setS("mute", map[bool]string{true: "yes", false: "no"}[!p.Muted()]) }

func (p *Player) Close() {
	atomic.StoreInt32(&p.quit, 1)
	if p.rc != nil {
		C.glassClearUpdateCb(p.rc)
		C.mpv_render_context_free(p.rc)
		p.rc = nil
	}
	if p.ctx != nil {
		C.mpv_terminate_destroy(p.ctx)
		p.ctx = nil
	}
}

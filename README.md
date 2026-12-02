# Glass Player

一个用 Go 写的极简本地视频播放器：无标题栏、界面全空、控制栏是一块真正做过光学计算的液态玻璃。

解码与色彩管理全部交给 libmpv（FFmpeg），Go 只负责窗口、交互和自绘 UI（OpenGL 3.3 Core）。

## 特性

**兼容性**

- 容器/编码由 FFmpeg 覆盖：H.264 / HEVC / AV1 / VP9 / ProRes / MPEG-2 / 各种音频（AAC / Opus / FLAC / AC3 / DTS …）
- HDR → SDR 色调映射：`tone-mapping=spline`、`hdr-compute-peak=yes`、`gamut-mapping-mode=perceptual`，10bit PQ / BT.2020 素材直接按 SDR 输出
- 硬件解码 `hwdec=auto-safe`，不支持时自动回落软件解码

**窗口**

- 无标题栏（Windows 上 GLFW `Decorated=false`），`WM_NCCALCSIZE` 去掉非客户区，四角圆角、1px 描边由 DWM 自己画，代码里没有任何自绘边框；macOS 保留原生窗口框，圆角/描边/投影/红绿灯都是系统的
- Windows：最小化 / 最大化 / 关闭三个按钮画在右上角，48×32 命中区，关闭按钮 hover 变红
- macOS：`FullSizeContentView` + 透明标题栏 + 隐藏标题，红绿灯留在左上角
- 边框可拖拽缩放（8px 边缘命中测试），顶部 34px 是拖拽带

**液态玻璃控制栏**

不是贴一张模糊图。`shaders.go` 里的 `fsGlass` 按光学模型逐像素计算：

1. 高度场 `h(px)`：边缘三次缓出到厚度，叠加整体微凸的 dome，再叠加点击涟漪的高斯隆起 → 曲面是活的
2. 数值微分求法线 → Snell 折射 `refract()`，偏移量 = 厚度 × tan(折射角)，在场景纹理上重取样
3. R / G / B 用三个不同折射率分别折射 → 真实色散（彩色边缘）
4. Beer-Lambert 吸收 `exp(-α·t)` → 厚处更深、偏青绿体色
5. Fresnel + 天光环境反射 + 两盏影棚高光 + 断面亮边 → 通透感
6. 沿折射方向 8 向环状取样 → 磨砂扩散

绘制时用 scissor + viewport 只光栅化面板矩形，成本只与面板面积相关。

**播放与交互**

- 右键画面：弹出**系统原生菜单**（Windows `TrackPopupMenu`、macOS `NSMenu`），列出所有音轨与字幕（内嵌 + 外挂），点击切换
- 外挂字幕/音轨自动识别（`sub-auto=fuzzy`、`audio-file-auto=fuzzy`，同名 `.srt/.ass` 自动挂载）
- 进度条悬停变粗并出现手柄，拖动实时 seek（120ms 节流）
- 播放中鼠标静止 2.2s，控制栏自动淡出
- 光标划到顶部时淡入显示文件名（带小投影）
- 在画面里按住拖动即移动窗口（走系统的 `WM_NCLBUTTONDOWN`，贴边分屏照旧）；只是点一下仍是播放/暂停
- 播放位置记忆：按「路径 + 大小 + 修改时间」记位置，存 `%AppData%\GlassPlayer\resume.json`，播放中每 15 秒与退出时落盘，重开续播（离结尾不足 10 秒或已看完则从头）
- 窗口尺寸按内容分辨率夹取：不足 1080p 拉到 1080 高，超过 2K 压到 1440 高，比例始终锁视频，同一支片子只调一次

## 构建（Windows）

依赖已放在 `third_party/`：

- `third_party/mpv`：mpv dev 包（`libmpv.dll.a`、`libmpv-2.dll`、`include/mpv`），来自 shinchiro/mpv-winbuild-cmake
- `third_party/glfw`：GLFW 3.4 预编译包（静态库 `lib-mingw-w64/libglfw3.a`）

需要一个完整的 MinGW-w64 工具链（w64devkit 即可，注意不能用缺 `cc1` 的残缺包）：

```powershell
$env:GP_GCC = "C:\path\to\w64devkit\bin\gcc.exe"
.\build.ps1            # 只构建
.\build.ps1 -Run       # 构建后启动
.\build.ps1 -Run -Video "D:\movie.mkv"
```

脚本会做三件事：把依赖复制到纯 ASCII 暂存路径 `C:\Users\Public\gp-build`（mingw 的 `ld` 无法处理含空格/中文的 `-L` 路径）、设置 `CGO_CFLAGS/LDFLAGS`、编译并把 `libmpv-2.dll` 拷到输出目录。

产物 `glassplayer.exe` 依赖同目录下的 `libmpv-2.dll`，分发时一起带走。

## 图标与安装（Windows）

图标资源在仓库里：

- `app.ico`：多尺寸（256/128/64/48/32/16），由 `_dev/icon` 从一张 PNG 裁边缩放生成
  （`go run ./_dev/icon <源图.png> app.ico`）
- `app.rc`：图标 ID 1 + 版本信息（产品名 C.player）
- `rsrc_windows_amd64.syso`：`windres` 编译出的资源对象，`go build` 会自动链接进 exe
  （重新生成：`windres -i app.rc -o rsrc_windows_amd64.syso -O coff`）

`build.ps1` 用 `-H windowsgui` 链接，双击不会闪控制台窗口。

安装到正式目录、登记「打开方式」并接管默认：

```powershell
.\install.ps1                          # 复制到 D:\0_app\播放_C.player\C.player.exe，登记并接管 15 个视频格式
.\install.ps1 -NoDefault               # 只登记「打开方式」，不动默认程序
.\install.ps1 -Dir "E:\某个目录"        # 装到别处
.\install.ps1 -Unregister              # 撤销登记
```

登记只写当前用户（`HKCU\Software\Classes`）：在 15 个视频扩展名的 `OpenWithProgids`
和 `Applications\C.player.exe` 下挂一条，右键 → 打开方式 → 选择其他应用里就会出现 C.player。

接管默认另写 `HKCU\...\Explorer\FileExts\<ext>\UserChoice`。Windows 只认带哈希的条目，
哈希算法照 Firefox 的实现来：`扩展名 + 用户 SID + ProgID + 键时间 FILETIME 高低位(8 位十六进制)
+ 固定 experience 串`，转小写后按 UTF-16 取先 MD5、再两路滚动混淆，8 字节 Base64；键时间截到分钟，
所以写完要回头核对键时间，跨分钟就重算一遍。实测 mp4 / mkv 双击直接进 C.player，系统不再改回。
## 快捷键

| 键 | 作用 |
| --- | --- |
| `Space` | 播放 / 暂停 |
| `←` / `→` | 后退 / 前进 5 秒（按住 `Shift` 为 30 秒） |
| `F` | 全屏 / 还原 |
| `M` | 静音 |
| `Esc` | 关闭菜单 / 退出全屏 |

也支持把视频文件直接拖进窗口；按住画面超过 0.45 秒会进入 1.5 倍速，松手回到 1 倍速。

## macOS

`window_darwin.go` + `window_darwin.c` 用 objc runtime 调 AppKit 设置全尺寸内容视图与透明标题栏，红绿灯保留在左侧。**这一支尚未在 macOS 上编译验证**：需要把 libmpv / GLFW 换成对应平台的库（`brew install mpv glfw`），并在 macOS 上 `go build`（cgo 需要 Xcode 命令行工具）。

## 代码结构

| 文件 | 职责 |
| --- | --- |
| `main.go` | GLFW 引导、窗口 hint、回调、主循环 |
| `mpv.go` | libmpv 的 cgo 绑定与 Player 封装（渲染、轨道、seek） |
| `mpv_cb.go` | render update 回调（置原子标志） |
| `gl.go` | Program / Texture / Framebuffer / 全屏四边形 / 裁剪 |
| `shaders.go` | 全部 GLSL：视频、液态玻璃、圆角矩形、SDF 图标、文字 |
| `glass.go` | GlassStyle / Ripple / GlassRenderer |
| `ui.go` | 布局、命中测试、输入、菜单、每帧渲染 |
| `text.go` | 字体光栅化 + R8 纹理缓存（按字号/文本缓存，FIFO 淘汰） |
| `window_windows.go` | Win32 子类化：无边框、缩放边、拖拽带、按钮区、DWM 圆角 |
| `window_darwin.go/.c` | AppKit 全尺寸内容视图（未验证） |
| `resume.go` | 播放位置记忆（读写 JSON） |
| `window_other.go` | 其它平台桩 |

## 已知限制

- macOS 分支未编译验证
- 未做逐帧精确的 PTS 同步，A/V 同步交给 mpv
- 玻璃的 `Dispersion` / `Mag` 是观感参数（真实玻璃折射率差约 0.02，肉眼几乎不可见，这里放大到 0.06~0.09 才有"色散"观感）

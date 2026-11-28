# Glass Player 构建脚本（Windows / MinGW-w64 + cgo）
#
# 做三件事：
#   1. 把 third_party 里的静态库/头文件复制到纯 ASCII 路径（mingw 的 ld 无法处理
#      含空格和中文的 -L 路径），并设置 CGO_CFLAGS / CGO_LDFLAGS；
#   2. 用指定的 gcc 编译（cc1 缺失的 mingw 会失败，默认用 w64devkit）；
#   3. 把 libmpv-2.dll 复制到输出目录，程序运行需要它。
#
# 用法：
#   .\build.ps1                 # 只构建
#   .\build.ps1 -Run            # 构建后启动
#   $env:GP_GCC="D:\mingw64\bin\gcc.exe"; .\build.ps1

param(
    [string]$Out = "glassplayer.exe",
    [switch]$Run,
    [string]$Video = ""
)

$ErrorActionPreference = "Stop"
$root = $PSScriptRoot
$stage = Join-Path $env:PUBLIC "gp-build"

Write-Host "== 准备依赖 ==" -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path (Join-Path $stage "lib"), (Join-Path $stage "include\mpv") | Out-Null

$mpvDev = Join-Path $root "third_party\mpv"
$glfwDir = Join-Path $root "third_party\glfw\glfw-3.4.bin.WIN64\lib-mingw-w64"
if (-not (Test-Path (Join-Path $mpvDev "libmpv.dll.a"))) {
    throw "缺少 third_party\mpv（libmpv 开发包），请先解压 mpv-dev-*.7z 到 third_party\mpv"
}
if (-not (Test-Path (Join-Path $glfwDir "libglfw3.a"))) {
    throw "缺少 third_party\glfw（GLFW 3.4 预编译包）"
}
Copy-Item -LiteralPath (Join-Path $mpvDev "libmpv.dll.a") -Destination (Join-Path $stage "lib") -Force
Copy-Item -LiteralPath (Join-Path $glfwDir "libglfw3.a") -Destination (Join-Path $stage "lib") -Force
Copy-Item -Path (Join-Path $mpvDev "include\mpv\*.h") -Destination (Join-Path $stage "include\mpv") -Force

# 选编译器：优先 GP_GCC，其次 w64devkit，最后 PATH 里的 gcc
$gcc = $env:GP_GCC
if (-not $gcc) {
    $cand = "C:\Users\$env:USERNAME\tools\w64devkit\w64devkit\bin\gcc.exe"
    if (Test-Path $cand) { $gcc = $cand }
}
if (-not $gcc) {
    $c = Get-Command gcc -ErrorAction SilentlyContinue
    if ($c) { $gcc = $c.Source }
}
if (-not $gcc) { throw "找不到可用的 gcc（cgo 需要 C 编译器）" }
Write-Host "gcc: $gcc"

$env:CC = $gcc
$env:CGO_CFLAGS = "-IC:/Users/Public/gp-build/include"
$env:CGO_LDFLAGS = "-LC:/Users/Public/gp-build/lib -lmpv -lglfw3 -lopengl32 -lgdi32 -luser32 -lshell32 -lole32 -limm32 -ldwmapi"

Write-Host "== 编译 ==" -ForegroundColor Cyan
Push-Location $root
try {
    go build -trimpath -ldflags "-s -w -H windowsgui" -o $Out .
} finally {
    Pop-Location
}

$outPath = Join-Path $root $Out
if (-not (Test-Path $outPath)) { throw "构建失败：未生成 $Out" }
Copy-Item -LiteralPath (Join-Path $mpvDev "libmpv-2.dll") -Destination $root -Force
Write-Host "完成：$outPath" -ForegroundColor Green

if ($Run) {
    if ($Video) { & $outPath $Video } else { & $outPath }
}

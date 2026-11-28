# 安装 C.player：把 exe 放进指定目录，并在当前用户下登记「打开方式」条目。
#
# 用法：
#   .\install.ps1                 # 安装 + 登记
#   .\install.ps1 -Unregister     # 只撤销登记
#
# 不设默认打开程序，也不接管任何扩展名的默认关联：
# 只在 .mp4/.mkv/... 的「打开方式」候选里出现（右键 → 打开方式 → 选择其他应用）。

param(
    [string]$Dir = "D:\0_app\播放_C.player",
    [switch]$Unregister
)

$ErrorActionPreference = "Stop"
$appName = "C.player"
$exeName = "C.player.exe"
$progId  = "C.player.Video"
$exts = ".mp4", ".mkv", ".mov", ".avi", ".webm", ".flv", ".m4v",
        ".ts", ".m2ts", ".wmv", ".mpg", ".mpeg", ".rmvb", ".ogv", ".3gp"

function Notify-Shell {
    Add-Type -Namespace W -Name Shell -MemberDefinition @'
[DllImport("shell32.dll")] public static extern void SHChangeNotify(int eventId, uint flags, IntPtr item1, IntPtr item2);
'@ -ErrorAction SilentlyContinue
    [W.Shell]::SHChangeNotify(0x08000000, 0, [IntPtr]::Zero, [IntPtr]::Zero) # SHCNE_ASSOCCHANGED
}

if ($Unregister) {
    $cls = "HKCU:\Software\Classes"
    Remove-Item -LiteralPath "$cls\Applications\$exeName" -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath "$cls\$progId" -Recurse -Force -ErrorAction SilentlyContinue
    foreach ($e in $exts) {
        Remove-ItemProperty -LiteralPath "$cls\$e\OpenWithProgids" -Name $progId -ErrorAction SilentlyContinue
    }
    Notify-Shell
    Write-Host "已撤销「打开方式」登记" -ForegroundColor Yellow
    return
}

# 1) 复制正式版
$srcExe = Join-Path $PSScriptRoot "glassplayer.exe"
$srcDll = Join-Path $PSScriptRoot "libmpv-2.dll"
foreach ($f in $srcExe, $srcDll) {
    if (-not (Test-Path -LiteralPath $f)) { throw "缺少 $f，先跑 .\build.ps1" }
}
New-Item -ItemType Directory -Force -Path $Dir | Out-Null
$dstExe = Join-Path $Dir $exeName
Get-Process -Name ([IO.Path]::GetFileNameWithoutExtension($exeName)) -ErrorAction SilentlyContinue | Stop-Process -Force
Copy-Item -LiteralPath $srcExe -Destination $dstExe -Force
Copy-Item -LiteralPath $srcDll -Destination (Join-Path $Dir "libmpv-2.dll") -Force
Write-Host "已安装：$dstExe" -ForegroundColor Green

# 2) 登记「打开方式」
$cls = "HKCU:\Software\Classes"
$appKey = "$cls\Applications\$exeName"
New-Item -ItemType Directory -Force -Path $appKey, "$appKey\shell\open\command", "$appKey\DefaultIcon", "$appKey\SupportedTypes" | Out-Null
New-ItemProperty -LiteralPath $appKey -Name "FriendlyAppName" -Value $appName -PropertyType String -Force | Out-Null
Set-Item -LiteralPath "$appKey\DefaultIcon" -Value "`"$dstExe`",0"
Set-Item -LiteralPath "$appKey\shell\open\command" -Value "`"$dstExe`" `"%1`""
foreach ($e in $exts) {
    New-ItemProperty -LiteralPath "$appKey\SupportedTypes" -Name $e -Value "" -PropertyType String -Force | Out-Null
}

$progKey = "$cls\$progId"
New-Item -ItemType Directory -Force -Path $progKey, "$progKey\shell\open\command", "$progKey\DefaultIcon" | Out-Null
Set-Item -LiteralPath $progKey -Value "视频文件"
New-ItemProperty -LiteralPath $progKey -Name "FriendlyTypeName" -Value "$appName 视频" -PropertyType String -Force | Out-Null
Set-Item -LiteralPath "$progKey\DefaultIcon" -Value "`"$dstExe`",0"
Set-Item -LiteralPath "$progKey\shell\open\command" -Value "`"$dstExe`" `"%1`""

# 候选列表：各扩展名挂上 OpenWithProgids，不动默认值
foreach ($e in $exts) {
    $ow = "$cls\$e\OpenWithProgids"
    New-Item -ItemType Directory -Force -Path $ow | Out-Null
    New-ItemProperty -LiteralPath $ow -Name $progId -Value "" -PropertyType String -Force | Out-Null
}

Notify-Shell
Write-Host "已在「打开方式」登记 $appName（$($exts.Count) 个视频格式，未改默认关联）" -ForegroundColor Green

param(
    [string]$Exe = "E:\000 app\视频播放器\glassplayer.exe",
    [string]$Video = "$env:TEMP\gp-samples\demo.mp4",
    [int]$Wait = 5,
    [string]$Shot = "$env:TEMP\gp-samples\shot.png",
    [int]$MouseX = 1120,
    [int]$MouseY = 1120,
    [switch]$RightClick,
    [switch]$Click
)

Add-Type @'
using System;
using System.Runtime.InteropServices;
public struct RECT { public int Left, Top, Right, Bottom; }
public class Win {
  [DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr v);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int n);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, int dx, int dy, uint d, UIntPtr e);
}
'@
try { [Win]::SetProcessDpiAwarenessContext([IntPtr](-4)) | Out-Null } catch {}

Get-Process glassplayer -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 500
$p = Start-Process -FilePath $Exe -ArgumentList @("$Video") -PassThru
Start-Sleep -Seconds $Wait
if ($p.HasExited) { Write-Output "EXITED code=$($p.ExitCode)"; exit 1 }
$h = (Get-Process -Id $p.Id).MainWindowHandle
[Win]::ShowWindow($h, 5) | Out-Null
[Win]::SetForegroundWindow($h) | Out-Null
Start-Sleep -Milliseconds 400

$r = New-Object RECT
[Win]::GetWindowRect($h, [ref]$r) | Out-Null
[Win]::SetCursorPos($r.Left + 400, $r.Top + 300) | Out-Null
Start-Sleep -Milliseconds 150
for ($i = 1; $i -le 10; $i++) {
    $x = [int]($r.Left + 400 + ($MouseX - 400) * $i / 10)
    $y = [int]($r.Top + 300 + ($MouseY - 300) * $i / 10)
    [Win]::SetCursorPos($x, $y) | Out-Null
    Start-Sleep -Milliseconds 60
}
Start-Sleep -Milliseconds 500
if ($RightClick) {
    [Win]::mouse_event(0x0008, 0, 0, 0, [UIntPtr]::Zero)
    [Win]::mouse_event(0x0010, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 600
}
if ($Click) {
    [Win]::mouse_event(0x0002, 0, 0, 0, [UIntPtr]::Zero)
    [Win]::mouse_event(0x0004, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 600
}
$w = $r.Right - $r.Left
$hh = $r.Bottom - $r.Top
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$bmp = New-Object System.Drawing.Bitmap $w, $hh
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($r.Left, $r.Top, 0, 0, (New-Object System.Drawing.Size $w, $hh))
$bmp.Save($Shot, [System.Drawing.Imaging.ImageFormat]::Png)
$g.Dispose(); $bmp.Dispose()
Write-Output "saved $Shot ($w x $hh) pid=$($p.Id)"

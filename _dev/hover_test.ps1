param(
    [string]$Exe = "E:\000 app\视频播放器\glassplayer.exe",
    [string]$Video = "$env:TEMP\gp-samples\demo.mp4",
    [switch]$Keep
)

Add-Type @'
using System;
using System.Runtime.InteropServices;
public struct RECT { public int Left, Top, Right, Bottom; }
public class Win {
  [DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr v);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, int dx, int dy, uint d, UIntPtr e);
}
'@
try { [Win]::SetProcessDpiAwarenessContext([IntPtr](-4)) | Out-Null } catch {}

if (-not $Keep) {
    Get-Process glassplayer -ErrorAction SilentlyContinue | Stop-Process -Force
    Start-Sleep -Milliseconds 500
}
$env:GLASSPLAYER_DEBUG = "1"
$log = "$env:TEMP\gp-samples\hover.log"
$p = if ($Keep) { Get-Process glassplayer | Select-Object -First 1 } else { Start-Process -FilePath $Exe -ArgumentList @("$Video") -PassThru -RedirectStandardError $log }
if (-not $Keep) { Start-Sleep -Seconds 5 }
if ($p.HasExited) { Write-Output "EXITED code=$($p.ExitCode)"; exit 1 }
$h = (Get-Process -Id $p.Id).MainWindowHandle
[Win]::SetForegroundWindow($h) | Out-Null
Start-Sleep -Milliseconds 600

$r = New-Object RECT
[Win]::GetWindowRect($h, [ref]$r) | Out-Null
$w = $r.Right - $r.Left
$hh = $r.Bottom - $r.Top
Write-Output "rect=$($r.Left),$($r.Top),$($r.Right),$($r.Bottom) size=$w x $hh"

function Shot($name) {
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    $bmp = New-Object System.Drawing.Bitmap $w, $hh
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen($r.Left, $r.Top, 0, 0, (New-Object System.Drawing.Size $w, $hh))
    $path = "$env:TEMP\gp-samples\hover-$name.png"
    $bmp.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
    $g.Dispose(); $bmp.Dispose()
    Write-Output "shot $path"
}

function MoveTo($px, $py) {
    [Win]::SetCursorPos([int]($r.Left + $px), [int]($r.Top + $py)) | Out-Null
}

# 1) cursor resting in the middle of the video, wait for the bar to auto-hide
MoveTo ($w / 2) ($hh / 2)
Start-Sleep -Milliseconds 3500
Shot "video-idle"

# 2) move to the very bottom (control bar hot zone), should come back
MoveTo ($w / 2) ([int]($hh - 12))
Start-Sleep -Milliseconds 600
Shot "bottom"

# 3) move outside the window entirely, wait, both bar and title must be gone
[Win]::SetCursorPos([int]($r.Right + 80), [int]($r.Top + 40)) | Out-Null
Start-Sleep -Milliseconds 3000
Shot "outside"

# 4) title zone: move to the top edge, wait
MoveTo ([int]($w / 2)) 6
Start-Sleep -Milliseconds 800
Shot "title"

# 5) leave again
[Win]::SetCursorPos([int]($r.Right + 80), [int]($r.Top + 40)) | Out-Null
Start-Sleep -Milliseconds 1500
Shot "outside2"

# 6) click the play button (bar visible first)
MoveTo ($w / 2) ([int]($hh - 40))
Start-Sleep -Milliseconds 300
[Win]::mouse_event(0x0002, 0, 0, 0, [UIntPtr]::Zero)
[Win]::mouse_event(0x0004, 0, 0, 0, [UIntPtr]::Zero)
Start-Sleep -Milliseconds 700
Shot "clicked"

# 7) leave again
[Win]::SetCursorPos([int]($r.Right + 80), [int]($r.Top + 40)) | Out-Null
Start-Sleep -Milliseconds 2500
Shot "paused-outside"
Write-Output "done pid=$($p.Id)"

param(
    [string]$Video = "$env:TEMP\gp-samples\demo.mp4",
    [int]$ItemX = 1150,
    [int]$ItemY = 843,
    [string]$Shot = "$env:TEMP\gp-samples\menu_click.png"
)
# 右键打开菜单 → 移动光标到某项 → 左键点击 → 再右键打开 → 截图验证
Add-Type @'
using System; using System.Runtime.InteropServices;
public struct RECT2 { public int Left, Top, Right, Bottom; }
public class MW {
  [DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr v);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT2 r);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, int dx, int dy, uint d, UIntPtr e);
}
'@
try { [MW]::SetProcessDpiAwarenessContext([IntPtr](-4)) | Out-Null } catch {}

Get-Process glassplayer -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 500
$p = Start-Process -FilePath "E:\000 app\视频播放器\glassplayer.exe" -ArgumentList @("$Video") -PassThru
Start-Sleep -Seconds 4
if ($p.HasExited) { "EXITED $($p.ExitCode)"; exit 1 }
$h = (Get-Process -Id $p.Id).MainWindowHandle
[MW]::SetForegroundWindow($h) | Out-Null
Start-Sleep -Milliseconds 300
$r = New-Object RECT2
[MW]::GetWindowRect($h, [ref]$r) | Out-Null

function MoveTo($x, $y) {
    for ($i = 1; $i -le 6; $i++) {
        $px = [int]($script:cursorX + ($x - $script:cursorX) * $i / 6)
        $py = [int]($script:cursorY + ($y - $script:cursorY) * $i / 6)
        [MW]::SetCursorPos($r.Left + $px, $r.Top + $py) | Out-Null
        Start-Sleep -Milliseconds 60
    }
    $script:cursorX = $x; $script:cursorY = $y
}

$script:cursorX = 400; $script:cursorY = 300
MoveTo 1100 700
Start-Sleep -Milliseconds 300
[MW]::mouse_event(0x0008, 0, 0, 0, [UIntPtr]::Zero)
[MW]::mouse_event(0x0010, 0, 0, 0, [UIntPtr]::Zero)
Start-Sleep -Milliseconds 500

MoveTo $ItemX $ItemY
Start-Sleep -Milliseconds 400
[MW]::mouse_event(0x0002, 0, 0, 0, [UIntPtr]::Zero)
[MW]::mouse_event(0x0004, 0, 0, 0, [UIntPtr]::Zero)
Start-Sleep -Milliseconds 600

MoveTo 1100 700
Start-Sleep -Milliseconds 200
[MW]::mouse_event(0x0008, 0, 0, 0, [UIntPtr]::Zero)
[MW]::mouse_event(0x0010, 0, 0, 0, [UIntPtr]::Zero)
Start-Sleep -Milliseconds 600

$w = $r.Right - $r.Left
$hh = $r.Bottom - $r.Top
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$bmp = New-Object System.Drawing.Bitmap $w, $hh
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($r.Left, $r.Top, 0, 0, (New-Object System.Drawing.Size $w, $hh))
$bmp.Save($Shot, [System.Drawing.Imaging.ImageFormat]::Png)
$g.Dispose(); $bmp.Dispose()
"saved $Shot"

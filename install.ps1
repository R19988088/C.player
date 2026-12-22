# 安装 C.player：把 exe 放进指定目录，登记「打开方式」，并接管视频/音频格式的默认打开。
#
# 用法：
#   .\install.ps1                 # 安装 + 登记 + 接管默认（视频 + 音频）
#   .\install.ps1 -NoDefault      # 只登记「打开方式」，不改默认程序
#   .\install.ps1 -Unregister     # 撤销上面所有登记，并把默认改回系统询问
#
# 只写当前用户（HKCU），不需要管理员。接管做法是：
#   1) HKCU\Software\Classes\.<ext> 默认值指向 C.player.Video（视频）或 C.player.Audio（音频）
#   2) 删掉该扩展名已有的 UserChoice（Windows 会拿它压过 Classes 默认），按官方哈希算法重写
#   3) 在「默认应用」里登记 Capabilities，方便在设置里一键改回/改到 C.player
# 文件图标藏在 exe 资源里：-101 = 视频文件图标，-102 = 音频文件图标（见 app.rc）。

param(
    [string]$Dir = "D:\0_app\播放_C.player",
    [switch]$NoDefault,
    [switch]$Unregister
)

$ErrorActionPreference = "Stop"
$appName = "C.player"
$exeName = "C.player.exe"
$videoProgId = "C.player.Video"
$audioProgId = "C.player.Audio"
$videoExts = ".mp4", ".mkv", ".mov", ".avi", ".webm", ".flv", ".m4v",
             ".ts", ".m2ts", ".wmv", ".mpg", ".mpeg", ".rmvb", ".ogv", ".3gp"
$audioExts = ".mp3", ".flac", ".wav", ".m4a", ".aac", ".ogg", ".oga", ".opus",
             ".wma", ".ape", ".aiff", ".aif", ".mka", ".wv", ".tta", ".tak",
             ".dsf", ".dff", ".ac3", ".dts", ".amr", ".m4b", ".caf", ".mp2", ".mpa"
$exts = $videoExts + $audioExts
$videoIconId = 101
$audioIconId = 102

function Get-ProgIdForExt([string]$ext) {
    if ($videoExts -contains $ext) { return $videoProgId }
    return $audioProgId
}

# 只在键不存在时才建。注意不能对已存在的注册表键用 New-Item -Force：
# PowerShell 会重建这个键，把里面已有的子键（别的程序的 OpenWithProgids 等）全删掉。
function Ensure-Key([string]$path) {
    if (-not (Test-Path -LiteralPath $path)) {
        New-Item -ItemType Directory -Force -Path $path | Out-Null
    }
}

function Notify-Shell {
    Add-Type -Namespace W -Name Shell -MemberDefinition @'
[DllImport("shell32.dll")] public static extern void SHChangeNotify(int eventId, uint flags, IntPtr item1, IntPtr item2);
'@ -ErrorAction SilentlyContinue
    [W.Shell]::SHChangeNotify(0x08000000, 0, [IntPtr]::Zero, [IntPtr]::Zero) # SHCNE_ASSOCCHANGED
}

# Windows 给 UserChoice 校验的哈希。算法来自 Firefox 的实现
# (browser/components/shell/WindowsUserChoice.cpp)：把「扩展名 + 用户 SID + ProgID
# + UserChoice 键时间的 FILETIME 高低位(8位十六进制) + 那句固定 experience 串」
# 转小写后按 UTF-16 编码，先 MD5 拿到两个种子，再按两个校验块滚动混淆，最后 8 字节 Base64。
Add-Type -TypeDefinition @'
using System;
using System.Text;
using System.Security.Cryptography;
using System.Runtime.InteropServices;

public static class WinUserChoiceHash {
    [StructLayout(LayoutKind.Sequential)]
    public struct FILETIME { public uint low; public uint high; }

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern int RegOpenKeyEx(IntPtr hKey, string subKey, int opts, int rights, out IntPtr phk);
    [DllImport("advapi32.dll", SetLastError = true)]
    static extern int RegQueryInfoKey(IntPtr hKey, IntPtr cls, IntPtr clsLen, IntPtr res,
        out int subKeys, out int maxSubKeyLen, out int maxClassLen, out int values,
        out int maxValueNameLen, out int maxValueLen, IntPtr secDesc, out FILETIME lastWrite);
    [DllImport("advapi32.dll", SetLastError = true)]
    static extern int RegCloseKey(IntPtr hKey);

    // UserChoice 键的最后写入时间（注册表里是 UTC 的 FILETIME）
    public static long KeyFileTime(string subKey) {
        IntPtr hk;
        int rc = RegOpenKeyEx(new IntPtr(unchecked((int)0x80000001)), subKey, 0, 0x20019, out hk);
        if (rc != 0) throw new Exception("RegOpenKeyEx failed: " + rc);
        FILETIME ft;
        rc = RegQueryInfoKey(hk, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, out _, out _, out _, out _, out _, out _, IntPtr.Zero, out ft);
        RegCloseKey(hk);
        if (rc != 0) throw new Exception("RegQueryInfoKey failed: " + rc);
        return ((long)ft.high << 32) | ft.low;
    }

    static uint WordSwap(uint v) { return (v >> 16) | (v << 16); }

    public static string Compute(string ext, string sid, string progId, long ft) {
        const string exp = "User Choice set via Windows User Experience {D18B6DD5-6124-4341-9318-804003BAFA0B}";
        uint high = (uint)(ft >> 32);
        uint low  = (uint)(ft & 0xFFFFFFFFL);
        string s = ext + sid + progId + high.ToString("x8") + low.ToString("x8") + exp;
        s = s.ToLowerInvariant();

        byte[] bytes = Encoding.Unicode.GetBytes(s + "\0");
        byte[] md5;
        using (var m = MD5.Create()) { md5 = m.ComputeHash(bytes); }
        uint m0 = BitConverter.ToUInt32(md5, 0);
        uint m1 = BitConverter.ToUInt32(md5, 4);

        uint[][] c0 = {
            new uint[] { m0 | 1, 0xCF98B111u, 0x87085B9Fu, 0x12CEB96Du, 0x257E1D83u },
            new uint[] { m1 | 1, 0xA27416F5u, 0xD38396FFu, 0x7C932B89u, 0xBFA49F69u }
        };
        uint[][] c1 = {
            new uint[] { m0 | 1, 0xEF0569FBu, 0x689B6B9Fu, 0x79F8A395u, 0xC3EFEA97u },
            new uint[] { m1 | 1, 0xC31713DBu, 0xDDCD1F0Fu, 0x59C3AF2Du, 0x35BD1EC9u }
        };

        uint h0 = 0, h1 = 0, h0Acc = 0, h1Acc = 0;
        int blocks = bytes.Length / 8;
        for (int i = 0; i < blocks; i++) {
            for (int j = 0; j < 2; j++) {
                uint input = BitConverter.ToUInt32(bytes, (i * 2 + j) * 4);
                uint[] a = c0[j], b = c1[j];

                h0 += input;
                h0 *= a[0];
                h0 = WordSwap(h0) * a[1];
                h0 = WordSwap(h0) * a[2];
                h0 = WordSwap(h0) * a[3];
                h0 = WordSwap(h0) * a[4];
                h0Acc += h0;

                h1 += input;
                h1 = WordSwap(h1) * b[1] + h1 * b[0];
                h1 = (h1 >> 16) * b[2] + h1 * b[3];
                h1 = WordSwap(h1) * b[4] + h1;
                h1Acc += h1;
            }
        }

        byte[] outb = new byte[8];
        Buffer.BlockCopy(BitConverter.GetBytes(h0 ^ h1), 0, outb, 0, 4);
        Buffer.BlockCopy(BitConverter.GetBytes(h0Acc ^ h1Acc), 0, outb, 4, 4);
        return Convert.ToBase64String(outb);
    }
}
'@

function Get-UserChoiceHash([string]$ext, [string]$progId, [long]$fileTime) {
    $sid = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    return [WinUserChoiceHash]::Compute($ext, $sid, $progId, $fileTime)
}

# 键时间截到分钟（秒、毫秒归零），与系统校验时的取整方式一致
function Get-KeyMinuteTime([string]$subKey) {
    $ft = [WinUserChoiceHash]::KeyFileTime($subKey)
    $dt = [DateTime]::FromFileTimeUtc($ft)
    $dt = $dt.AddSeconds(-$dt.Second).AddTicks(-($dt.Ticks % 10000000))
    return $dt.ToFileTimeUtc()
}

$cls = "HKCU:\Software\Classes"
$userChoiceRoot = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts"

if ($Unregister) {
    Remove-Item -LiteralPath "$cls\Applications\$exeName" -Recurse -Force -ErrorAction SilentlyContinue
    foreach ($pid_ in $videoProgId, $audioProgId) {
        Remove-Item -LiteralPath "$cls\$pid_" -Recurse -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath "HKCU:\Software\$appName" -Recurse -Force -ErrorAction SilentlyContinue
    Remove-ItemProperty -LiteralPath "HKCU:\Software\RegisteredApplications" -Name $appName -ErrorAction SilentlyContinue
    foreach ($e in $exts) {
        foreach ($pid_ in $videoProgId, $audioProgId) {
            Remove-ItemProperty -LiteralPath "$cls\$e\OpenWithProgids" -Name $pid_ -ErrorAction SilentlyContinue
        }
        $k = "$cls\$e"
        if (Test-Path -LiteralPath $k) {
            $cur = (Get-Item -LiteralPath $k).GetValue("")
            if ($cur -eq $videoProgId -or $cur -eq $audioProgId) {
                Remove-ItemProperty -LiteralPath $k -Name "(default)" -ErrorAction SilentlyContinue
            }
        }
        $uc = "$userChoiceRoot\$e\UserChoice"
        if (Test-Path -LiteralPath $uc) {
            $ucProg = (Get-ItemProperty -LiteralPath $uc -ErrorAction SilentlyContinue).ProgId
            if ($ucProg -eq $videoProgId -or $ucProg -eq $audioProgId) {
                Remove-Item -LiteralPath $uc -Force -ErrorAction SilentlyContinue
            }
        }
    }
    Notify-Shell
    Write-Host "已撤销登记与默认接管" -ForegroundColor Yellow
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

# 2) 「打开方式」候选
$appKey = "$cls\Applications\$exeName"
foreach ($p in $appKey, "$appKey\shell\open\command", "$appKey\DefaultIcon", "$appKey\SupportedTypes") { Ensure-Key $p }
New-ItemProperty -LiteralPath $appKey -Name "FriendlyAppName" -Value $appName -PropertyType String -Force | Out-Null
Set-Item -LiteralPath "$appKey\DefaultIcon" -Value "`"$dstExe`",0"
Set-Item -LiteralPath "$appKey\shell\open\command" -Value "`"$dstExe`" `"%1`""
foreach ($e in $exts) {
    New-ItemProperty -LiteralPath "$appKey\SupportedTypes" -Name $e -Value "" -PropertyType String -Force | Out-Null
}

# 两个文件类型：视频用胶片播放图标（资源 -101），音频用音符图标（资源 -102）
foreach ($spec in @(
    @{ Id = $videoProgId; TypeName = "视频文件"; Friendly = "$appName 视频"; IconId = $videoIconId },
    @{ Id = $audioProgId; TypeName = "音频文件"; Friendly = "$appName 音频"; IconId = $audioIconId }
)) {
    $progKey = "$cls\$($spec.Id)"
    foreach ($p in $progKey, "$progKey\shell\open\command", "$progKey\DefaultIcon") { Ensure-Key $p }
    Set-Item -LiteralPath $progKey -Value $spec.TypeName
    New-ItemProperty -LiteralPath $progKey -Name "FriendlyTypeName" -Value $spec.Friendly -PropertyType String -Force | Out-Null
    Set-Item -LiteralPath "$progKey\DefaultIcon" -Value "`"$dstExe`",-$($spec.IconId)"
    Set-Item -LiteralPath "$progKey\shell\open\command" -Value "`"$dstExe`" `"%1`""
}

foreach ($e in $exts) {
    $ow = "$cls\$e\OpenWithProgids"
    Ensure-Key $ow
    New-ItemProperty -LiteralPath $ow -Name (Get-ProgIdForExt $e) -Value "" -PropertyType String -Force | Out-Null
}

# 3) 在「默认应用」里登记（Capabilities），设置页可直接把视频/音频格式指给 C.player
$cap = "HKCU:\Software\$appName\Capabilities"
$fa = "$cap\FileAssociations"
Ensure-Key $cap; Ensure-Key $fa
New-ItemProperty -LiteralPath $cap -Name "ApplicationName" -Value $appName -PropertyType String -Force | Out-Null
New-ItemProperty -LiteralPath $cap -Name "ApplicationDescription" -Value "$appName 视频音频播放器" -PropertyType String -Force | Out-Null
New-ItemProperty -LiteralPath $cap -Name "ApplicationIcon" -Value "`"$dstExe`",0" -PropertyType String -Force | Out-Null
foreach ($e in $exts) {
    New-ItemProperty -LiteralPath $fa -Name $e -Value (Get-ProgIdForExt $e) -PropertyType String -Force | Out-Null
}
Ensure-Key "HKCU:\Software\RegisteredApplications"
New-ItemProperty -LiteralPath "HKCU:\Software\RegisteredApplications" -Name $appName -Value "Software\$appName\Capabilities" -PropertyType String -Force | Out-Null

# 4) 接管默认打开
if (-not $NoDefault) {
    foreach ($e in $exts) {
        $progId = Get-ProgIdForExt $e
        $k = "$cls\$e"
        Ensure-Key $k
        Set-Item -LiteralPath $k -Value $progId
        # Windows 真正认的是 UserChoice，且只接受带哈希的条目：
        # 删掉再按官方算法重写一条指向 C.player 的，默认打开才会真的切过来
        $fk = "$userChoiceRoot\$e"
        Ensure-Key $fk
        $uk = "$fk\UserChoice"
        if (Test-Path -LiteralPath $uk) { Remove-Item -LiteralPath $uk -Force -ErrorAction SilentlyContinue }
        Ensure-Key $uk
        New-ItemProperty -LiteralPath $uk -Name "ProgId" -Value $progId -PropertyType String -Force | Out-Null
        # 哈希按「UserChoice 键的最后写入时间（截到分钟）」算；写完如果跨了分钟就重算
        $rel = "Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\$e\UserChoice"
        for ($try = 0; $try -lt 4; $try++) {
            $t = Get-KeyMinuteTime $rel
            New-ItemProperty -LiteralPath $uk -Name "Hash" -Value (Get-UserChoiceHash $e $progId $t) -PropertyType String -Force | Out-Null
            if ((Get-KeyMinuteTime $rel) -eq $t) { break }
        }
    }
    Write-Host "已接管 $($videoExts.Count) 个视频格式 + $($audioExts.Count) 个音频格式的默认打开" -ForegroundColor Green
} else {
    Write-Host "只登记了「打开方式」，未改默认程序（-NoDefault）" -ForegroundColor Yellow
}

Notify-Shell
Write-Host "完成。若系统仍用旧程序打开，去 设置 → 应用 → 默认应用 里把 $appName 设为视频/音频默认。" -ForegroundColor Green
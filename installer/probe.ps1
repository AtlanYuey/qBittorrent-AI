param([string]$How)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @'
using System; using System.Runtime.InteropServices;
public static class Sh {
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)] public struct FI { public IntPtr h; public int i; public uint a; [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 260)] public string d; [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 80)] public string t; }
  [DllImport("shell32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SHGetFileInfoW(string p, uint a, ref FI f, uint n, uint fl);
  [DllImport("shell32.dll", CharSet = CharSet.Unicode)] public static extern void SHUpdateImageW(string p, int i, uint f, int n);
  [DllImport("shell32.dll")] public static extern void SHChangeNotify(int e, uint f, IntPtr a, IntPtr b);
  [DllImport("shell32.dll", CharSet = CharSet.Unicode, EntryPoint = "SHChangeNotify")] public static extern void Path(int e, uint f, string a, IntPtr b);
}
'@
function Look($name) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $m = New-Object System.Drawing.Bitmap 400, $b.Height
  [System.Drawing.Graphics]::FromImage($m).CopyFromScreen(0, 0, 0, 0, $m.Size)
  $g = 0; $p = 0
  foreach ($y in 0..($b.Height - 60)) { foreach ($x in 0..89) { $c = $m.GetPixel($x, $y)
    if ($c.R -gt 235 -and [Math]::Abs($c.G - 143) -lt 25 -and [Math]::Abs($c.B - 181) -lt 20) { $p++ }
    if ($c.R -lt 30 -and $c.G -gt 105 -and $c.G -lt 185 -and [Math]::Abs($c.G - $c.B - 12) -lt 14) { $g++ } } }
  Write-Host "::notice title=$How $name::$How | $name | 新图标的粉色 $p，旧图标的绿色 $g"
}
$dir = "$env:ProgramFiles\AY-Anime"; $exe = "$dir\AY-Anime.exe"
$lnk = @("$env:PUBLIC\Desktop\AY-Anime.lnk", "$([Environment]::GetFolderPath('Desktop'))\AY-Anime.lnk") | Where-Object { Test-Path $_ }
(New-Object -ComObject Shell.Application).MinimizeAll(); Start-Sleep 2
Start-Process got/test-tools/AY-Anime-Setup-2.0.0.exe -ArgumentList '/S' -Wait; Start-Sleep 4
$lnk = @("$env:PUBLIC\Desktop\AY-Anime.lnk", "$([Environment]::GetFolderPath('Desktop'))\AY-Anime.lnk") | Where-Object { Test-Path $_ } | Select-Object -First 1
Write-Host "快捷方式 $lnk"
Look '装好旧版'
Start-Process (Get-Item got/AY-Anime-Setup/*.exe) -ArgumentList '/S' -Wait; Start-Sleep 4
Look '装好新版'
switch ($How) {
  'wait' { Start-Sleep 45 }
  'flush' { [Sh]::SHChangeNotify(0x08000000, 0x1000, [IntPtr]::Zero, [IntPtr]::Zero) }
  'image' { foreach ($f in $exe, $lnk) { foreach ($s in 0x4000, 0x4001) { $i = New-Object Sh+FI; $null = [Sh]::SHGetFileInfoW($f, 0, [ref]$i, [Runtime.InteropServices.Marshal]::SizeOf($i), $s); Write-Host "$f $($i.i)"; [Sh]::SHUpdateImageW($exe, 0, 0, $i.i) } } }
  'item' { foreach ($f in $exe, $lnk) { [Sh]::Path(0x2000, 0x1005, $f, [IntPtr]::Zero) } }
  'ie4u' { Start-Process ie4uinit.exe -ArgumentList '-show' -Wait }
  'lnk' { Copy-Item internal/desktop/icon.ico "$dir\AY-Anime.ico"; $s = (New-Object -ComObject WScript.Shell).CreateShortcut($lnk); $s.IconLocation = "$dir\AY-Anime.ico,0"; $s.Save() }
}
Start-Sleep 4
Look "用了 $How"
Start-Sleep 15
Look "再等 15 秒"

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
# 用仓库里的安装脚本现编一个安装包，只改通知那一行。
& 7z x (Get-Item got/AY-Anime-Setup/*.exe) -obin -y | Out-Null
Get-ChildItem bin -Recurse -File | ForEach-Object FullName
$n = Get-Content installer/ay-anime.nsi -Raw -Encoding utf8
$old = "System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'"
if (-not $n.Contains($old)) { throw '没找到那一行' }
$f = "System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x1000, p 0, p 0)'"
$new = switch ($How) { 'as-is' { $old } 'flush' { $f } 'flush-late' { "Sleep 1500`r`n  $f" } 'flush-twice' { "$f`r`n  Sleep 1500`r`n  $f" } }
[IO.File]::WriteAllText("$PWD\installer\t.nsi", $n.Replace($old, $new), (New-Object Text.UTF8Encoding $true))
& "${env:ProgramFiles(x86)}\NSIS\makensis.exe" /V2 /DVERSION=2.5.1 '/DS=\' "/DBIN=$PWD\bin" "/DICON=$PWD\internal\desktop\icon.ico" "/DOUT=$PWD\t.exe" installer\t.nsi
if ($LASTEXITCODE) { throw 'makensis 出错' }
Start-Process "$PWD\t.exe" -ArgumentList '/S' -Wait
Look '刚装完'
Start-Sleep 4
Look '4 秒后'
Start-Sleep 15
Look '再等 15 秒'

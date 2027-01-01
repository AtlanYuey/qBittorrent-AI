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
try { Set-DisplayResolution -Width 1920 -Height 1080 -Force } catch { }
(New-Object -ComObject Shell.Application).MinimizeAll(); Start-Sleep 2
Start-Process got/test-tools/AY-Anime-Setup-2.0.0.exe -ArgumentList '/S' -Wait; Start-Sleep 4
$lnk = @("$env:PUBLIC\Desktop\AY-Anime.lnk", "$([Environment]::GetFolderPath('Desktop'))\AY-Anime.lnk") | Where-Object { Test-Path $_ } | Select-Object -First 1
Write-Host "快捷方式 $lnk"
# 模拟固定到任务栏的那种快捷方式：安装程序不会改它，图标取自 exe。
$w = New-Object -ComObject WScript.Shell; $q = $w.CreateShortcut("$([Environment]::GetFolderPath('Desktop'))\AY-Pin.lnk"); $q.TargetPath = $exe; $q.Save(); Start-Sleep 4
Look '装好旧版'
# 用仓库里的安装脚本现编一个安装包，只改通知那一行。
& 7z x (Get-Item got/AY-Anime-Setup/*.exe) -obin -y | Out-Null
Get-ChildItem bin -Recurse -File | ForEach-Object FullName
$n = Get-Content installer/ay-anime.nsi -Raw -Encoding utf8
Copy-Item core/ay-core.exe bin/ay-core.exe -Force
$old = "  nsExec::Exec /TIMEOUT=15000 '`"`$INSTDIR\ay-core.exe`" --icons'`n  Pop `$0`n"
$n = $n -replace "`r`n", "`n"
if (-not $n.Contains($old)) { throw '没找到那一行' }
$new = switch ($How) { 'core' { $old } 'core-alive' { "$old  Sleep 30000`n" } 'ps32' { '' } }
[IO.File]::WriteAllText("$PWD\installer\t.nsi", $n.Replace($old, $new), (New-Object Text.UTF8Encoding $true))
& "${env:ProgramFiles(x86)}\NSIS\makensis.exe" /V2 /DVERSION=2.5.1 '/DS=\' "/DBIN=$PWD\bin" "/DICON=$PWD\internal\desktop\icon.ico" "/DOUT=$PWD\t.exe" installer\t.nsi
if ($LASTEXITCODE) { throw 'makensis 出错' }
if ($How -eq 'core-alive') { Start-Process "$PWD\t.exe" -ArgumentList '/S'; Start-Sleep 18; Write-Host "::notice title=alive::安装程序还开着 $([bool](Get-Process t -ErrorAction SilentlyContinue))" }
else { Start-Process "$PWD\t.exe" -ArgumentList '/S' -Wait }
if ($How -eq 'ps32') {
  $c = 'Add-Type -Namespace A -Name B -MemberDefinition ''[DllImport("shell32.dll")] public static extern void SHChangeNotify(int e, uint f, IntPtr a, IntPtr b);''; [A.B]::SHChangeNotify(0x08000000, 0x1000, [IntPtr]::Zero, [IntPtr]::Zero); "位数 $([IntPtr]::Size * 8)"'
  & "$env:SystemRoot\SysWOW64\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -EncodedCommand ([Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($c)))
}
Look '刚装完'
Start-Sleep 4
Look '4 秒后'
Start-Sleep 15
Look '再等 15 秒'

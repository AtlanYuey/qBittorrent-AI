# 在真实 Windows 上安装、启动、检查、卸载。
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force smoke | Out-Null
function Check($name, $ok, $detail = '') {
  if ($ok) { Write-Host "::notice title=$name::通过 $detail" } else { Write-Host "::error title=$name::失败 $detail"; $script:failed = $true }
}
$setup = (Get-ChildItem dist/ZhuiFan-Setup-*.exe | Select-Object -First 1).FullName
Start-Process $setup -ArgumentList '/S' -Wait
$exe = "$env:ProgramFiles\ZhuiFan\ZhuiFan.exe"
Check '安装文件' (Test-Path $exe)
Add-Type -AssemblyName System.Drawing
Check '字体已安装' ((New-Object System.Drawing.Text.InstalledFontCollection).Families.Name -contains 'AtlanYuey Sans R SC SemiBold')
Check '开机自启' ((Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run').ZhuiFan -like '*--tray*')
$rule = netsh advfirewall firewall show rule name="ZhuiFan" verbose | Out-String
Check '防火墙规则' ($rule -match 'LocalSubnet')

Start-Process $exe
$ok = $false
foreach ($i in 1..40) {
  try { $r = Invoke-RestMethod http://127.0.0.1:8686/api/session; $ok = $true; break } catch { Start-Sleep -Milliseconds 500 }
}
Check '网页服务' $ok ($r | ConvertTo-Json -Compress)
$f = Invoke-WebRequest http://127.0.0.1:8686/api/font
Check '字体可下载' ($f.RawContentLength -gt 20MB) "$($f.RawContentLength) 字节"
$ip = (Get-NetIPAddress -AddressFamily IPv4 | Where-Object { $_.IPAddress -match '^(10|172|192)\.' } | Select-Object -First 1).IPAddress
if ($ip) {
  try { Invoke-RestMethod "http://${ip}:8686/api/state" | Out-Null; $code = 200 } catch { $code = [int]$_.Exception.Response.StatusCode }
  Check '未设密码时局域网被拒绝' ($code -eq 401) "$ip → $code"
}
Start-Sleep 12
$p = Get-Process ZhuiFan
Check '窗口标题' ($p.MainWindowTitle -eq '追番助手') $p.MainWindowTitle
Check 'WebView2 已加载' ($null -ne (Get-Process msedgewebview2 -ErrorAction SilentlyContinue))
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
function Shot($name) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
  $bmp.Save("$PWD\smoke\$name.png")
  # 同时把缩小的截图写进日志，方便在没有下载权限的环境里查看。
  $ms = New-Object System.IO.MemoryStream
  $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Jpeg)
  Write-Host "SHOT-$name-BEGIN"
  [Convert]::ToBase64String($ms.ToArray()) -split '(.{4000})' | Where-Object { $_ } | ForEach-Object { Write-Host $_ }
  Write-Host "SHOT-$name-END"
}
Add-Type @'
using System; using System.Runtime.InteropServices;
public static class Win { [StructLayout(LayoutKind.Sequential)] public struct R { public int L, T, Rt, B; }
[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out R r); }
'@
$wr = New-Object Win+R
[Win]::GetWindowRect($p.MainWindowHandle, [ref]$wr) | Out-Null
$a = [System.Windows.Forms.Screen]::PrimaryScreen.WorkingArea
Check '窗口完整显示' ($wr.L -ge $a.Left -and $wr.T -ge $a.Top -and $wr.Rt -le $a.Right -and $wr.B -le $a.Bottom) "$($wr.L),$($wr.T)-$($wr.Rt),$($wr.B) / $a"
Shot 'window'
# 关闭窗口后应继续在后台运行，再次启动应重新显示窗口，而不是多开。
$p.CloseMainWindow() | Out-Null
Start-Sleep 3
Check '关窗后继续运行' (@(Get-Process ZhuiFan -ErrorAction SilentlyContinue).Count -eq 1)
Start-Process $exe
Start-Sleep 8
$p = @(Get-Process ZhuiFan)
Check '单实例' ($p.Count -eq 1) "进程数 $($p.Count)"
Check '再次启动会显示窗口' ($p[0].MainWindowTitle -eq '追番助手') $p[0].MainWindowTitle
Shot 'reopened'
# 机密应加密保存。
$body = @{ config = @{ root = "$env:TEMP\追番"; qb = @{ url = 'http://127.0.0.1:8080'; user = 'admin'; pass = 'PlainSecret' } } } | ConvertTo-Json -Depth 5
Invoke-RestMethod http://127.0.0.1:8686/api/config -Method Post -Headers @{ 'X-ZF' = '1' } -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes($body)) | Out-Null
$cfg = Get-Content "$env:APPDATA\ZhuiFan\config.json" -Raw -Encoding utf8
Check '密码已加密' ($cfg -match '"pass": "enc:' -and $cfg -notmatch 'PlainSecret')
Check '中文目录' (Test-Path "$env:TEMP\追番")
Copy-Item "$env:APPDATA\ZhuiFan\zhuifan.log" smoke/
# 覆盖安装，再卸载。
Start-Process $setup -ArgumentList '/S' -Wait
Check '覆盖安装' (Test-Path $exe)
Start-Process "$env:ProgramFiles\ZhuiFan\uninstall.exe" -ArgumentList '/S' -Wait
Start-Sleep 6
Check '卸载' (-not (Test-Path $exe))
Check '卸载保留设置' (Test-Path "$env:APPDATA\ZhuiFan\config.json")
if ($failed) { exit 1 }

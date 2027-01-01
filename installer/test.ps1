# 在真实 Windows 上检查：装 1.0 → 直接装新版转换 → 数据都在 → 用界面走一遍 → 卸载 → 全新安装 → 从 2.0 升级 → 从 2.5.2 换成新版。
# 参数：新安装包、1.0 安装包、2.0 安装包、2.5.2 安装包、假 AI 程序。
param([string]$Setup, [string]$OldSetup, [string]$Setup20, [string]$Setup25, [string]$FakeAI)
$ErrorActionPreference = 'Stop'
$Setup, $OldSetup, $Setup20, $Setup25, $FakeAI = $Setup, $OldSetup, $Setup20, $Setup25, $FakeAI | ForEach-Object { (Resolve-Path $_).Path }
New-Item -ItemType Directory -Force out | Out-Null
$out = "$PWD\out"
$here = $PSScriptRoot
$script:failed = $false
function Check($name, $ok, $detail = '') {
  if ($ok) { Write-Host "::notice title=$name::通过 $name $detail" } else { Write-Host "::error title=$name::失败 $name $detail"; $script:failed = $true }
}
function Until($sec, $what) {
  $end = (Get-Date).AddSeconds($sec)
  while ((Get-Date) -lt $end) { try { $r = & $what; if ($r) { return $r } } catch { }; Start-Sleep -Milliseconds 300 }
  return $null
}
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @'
using System; using System.Runtime.InteropServices;
public static class Win { [StructLayout(LayoutKind.Sequential)] public struct R { public int L, T, Rt, B; }
[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out R r);
[DllImport("user32.dll")] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr w, IntPtr l);
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowW(string c, string t);
[DllImport("user32.dll")] public static extern bool PostMessageW(IntPtr h, uint m, IntPtr w, IntPtr l); }
'@
# 把图片缩成 JPEG 写进日志，没有下载权限的环境里也能看。
function Log-Image($bmp, $name) {
  $ms = New-Object System.IO.MemoryStream
  $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Jpeg)
  $s = [Convert]::ToBase64String($ms.ToArray())
  Write-Host "SHOT-$name-BEGIN"
  for ($i = 0; $i -lt $s.Length; $i += 8000) { Write-Host $s.Substring($i, [Math]::Min(8000, $s.Length - $i)) }
  Write-Host "SHOT-$name-END"
}
function Screen-Shot($name) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
  [System.Drawing.Graphics]::FromImage($bmp).CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
  $bmp.Save("$out\$name.png"); Log-Image $bmp $name
}
# 测试机默认开着“请勿打扰”，通知只进通知中心；到系统设置里关掉它，才能截到弹出来的样子。关不掉也不影响检查。
function Allow-Toast {
  try {
    Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
    Start-Process 'ms-settings:notifications'; Start-Sleep 6
    $c = New-Object System.Windows.Automation.PropertyCondition ([System.Windows.Automation.AutomationElement]::IsTogglePatternAvailableProperty), $true
    foreach ($e in [System.Windows.Automation.AutomationElement]::RootElement.FindAll('Descendants', $c)) {
      $t = $e.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern)
      Write-Host "开关：$($e.Current.Name) [$($e.Current.AutomationId)] $($t.Current.ToggleState)"
      if ($e.Current.Name -match 'disturb' -and $t.Current.ToggleState -eq 'On') { $t.Toggle(); Write-Host '已关掉请勿打扰' }
    }
  } catch { Write-Host "关不掉请勿打扰：$_" }
  Get-Process SystemSettings -ErrorAction SilentlyContinue | Stop-Process -Force
}
$dir = "$env:ProgramFiles\AY-Anime"; $exe = "$dir\AY-Anime.exe"; $data = "$env:APPDATA\AY-Anime"
# 按脚本操作界面。
function Run-UI($name, $lines, $more = @()) {
  Set-Content "$out\$name.txt" $lines -Encoding utf8
  $p = Start-Process $exe -ArgumentList (@('--script', "`"$out\$name.txt`"", '--out', "`"$out`"", '--w', '1160', '--h', '700') + $more) -PassThru -RedirectStandardOutput "$out\$name.log"
  $null = $p.Handle
  if (-not $p.WaitForExit(90000)) { $p.Kill(); Check "界面：$name" $false '超时' } else { Check "界面：$name" ($p.ExitCode -eq 0) "退出码 $($p.ExitCode)" }
  Get-Content "$out\$name.log" -Encoding utf8 | Write-Host
  foreach ($l in $lines) { if ($l -match '^shot (.+)$' -and (Test-Path "$out\$($Matches[1]).png")) { $b = [System.Drawing.Image]::FromFile("$out\$($Matches[1]).png"); Log-Image $b $Matches[1]; $b.Dispose() } }
  if (Test-Path "$out\failed.png") { $b = [System.Drawing.Image]::FromFile("$out\failed.png"); Log-Image $b "$name-failed"; $b.Dispose(); Remove-Item "$out\failed.png" }
  if (Test-Path "$data\ui-error.log") { Write-Host "ui-error.log：$(Get-Content "$data\ui-error.log" -Raw)"; Remove-Item "$data\ui-error.log" }
}
function Core { Get-Content "$data\core.json" -Raw | ConvertFrom-Json }
function Api($path, $body) {
  $c = Core; $h = @{ Authorization = "Bearer $($c.key)"; 'X-ZF' = '1' }; $u = "http://127.0.0.1:$($c.port)/api/$path"
  if ($null -eq $body) { return Invoke-RestMethod $u -Headers $h -TimeoutSec 20 }
  Invoke-RestMethod $u -Method Post -Headers $h -TimeoutSec 60 -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes(($body | ConvertTo-Json -Depth 6)))
}
function Rules($n) { (netsh advfirewall firewall show rule name="$n" verbose | Out-String) }
# 数一数新图标里播放键的粉色有几个点，用来判断显示的是不是新图标。
function Dots($b, $w, $h) {
  $n = 0
  foreach ($y in 0..($h - 1)) { foreach ($x in 0..($w - 1)) { $c = $b.GetPixel($x, $y); if ($c.A -gt 200 -and $c.R -gt 235 -and [Math]::Abs($c.G - 143) -lt 25 -and [Math]::Abs($c.B - 181) -lt 20) { $n++ } } }
  $n
}
function Pink($path) { $b = [System.Drawing.Icon]::ExtractAssociatedIcon($path).ToBitmap(); Dots $b $b.Width $b.Height }
# 桌面最左边一列图标里的粉色点数。
function Desktop($name) {
  (New-Object -ComObject Shell.Application).MinimizeAll(); Start-Sleep 3; Screen-Shot $name | Out-Null
  $b = [System.Drawing.Image]::FromFile("$out\$name.png"); $n = Dots $b 90 800; $b.Dispose(); $n
}
function Listed { Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\AY-Anime' }
function Task { Get-ScheduledTask -TaskName AY-Anime -ErrorAction SilentlyContinue }
function Tray { Get-Process ay-tray -ErrorAction SilentlyContinue }
function RunKey { Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' }
$os = Get-CimInstance Win32_OperatingSystem
Write-Host "::notice title=系统::$($os.Caption) $($os.Version)"
try { Set-DisplayResolution -Width 1920 -Height 1080 -Force; Start-Sleep 2 } catch { Write-Host "分辨率没改成：$_" }
$fake = Start-Process $FakeAI -PassThru

Write-Host '==== 零、桌面上的旧图标会换成新的 ===='
# 要放在最前面：Windows 按文件位置记着图标，这台机器上还没出现过新图标时才测得准。
Start-Process $Setup20 -ArgumentList '/S' -Wait
$a = Desktop 'desktop-old'
Start-Process $Setup -ArgumentList '/S' -Wait
$sw = [Diagnostics.Stopwatch]::StartNew()
do { $b = Desktop 'desktop-new' } until ($b - $a -ge 20 -or $sw.Elapsed.TotalSeconds -gt 20)
Check '升级后桌面图标马上换新' ($b - $a -ge 20) "粉色点 $a → $b，$([math]::Round($sw.Elapsed.TotalSeconds)) 秒"
Start-Process "$dir\uninstall.exe" -ArgumentList '/S' -Wait; Start-Sleep 6
if (Test-Path $data) { Move-Item $data "$out\icon-data" }

Write-Host '==== 一、装 1.0，追一部番 ===='
Start-Process $OldSetup -ArgumentList '/S' -Wait
$old = "$env:ProgramFiles\ZhuiFan"
Check '装好 1.0' (Test-Path "$old\ZhuiFan.exe")
Start-Process "$old\ZhuiFan.exe" -ArgumentList '--tray'
$null = Until 30 { Invoke-RestMethod http://127.0.0.1:8686/api/session }
function OldApi($path, $body) { Invoke-RestMethod "http://127.0.0.1:8686/api/$path" -Method Post -Headers @{ 'X-ZF' = '1' } -ContentType 'application/json; charset=utf-8' -TimeoutSec 60 -Body ([Text.Encoding]::UTF8.GetBytes(($body | ConvertTo-Json -Depth 6))) }
$root = "$env:TEMP\追番"
OldApi config @{ config = @{ root = $root; seedRatio = 3.5; qb = @{ url = 'http://127.0.0.1:8080'; user = 'admin'; pass = 'PlainSecret' } } } | Out-Null
$added = $false
foreach ($i in 1..3) { try { $added = (OldApi add @{ ID = 622288; Typed = 'FX 战士久留美' }).name; break } catch { Write-Host $_; Start-Sleep 3 } }
Check '1.0 里追了一部番' $added $added
Start-Sleep 2

Write-Host '==== 二、不卸载，直接装新版 ===='
Start-Process $Setup -ArgumentList '/S' -Wait
Check '新程序' ((Test-Path $exe) -and (Test-Path "$dir\ay-core.exe") -and (Test-Path "$dir\fonts\AtlanYueySansSC-Regular.ttf"))
Check '旧程序已清掉' (-not (Test-Path $old) -and -not (Get-Process ZhuiFan -ErrorAction SilentlyContinue))
Check '旧卸载项已清掉' (-not (Test-Path 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\ZhuiFan'))
$k = Listed
Check '应用列表' ($k.DisplayName -eq 'AY-Anime' -and $k.InstallLocation -eq $dir) "$($k.DisplayName) $($k.DisplayVersion)"
Check '防火墙规则' ((Rules 'AY-Anime') -match 'LocalSubnet' -and (Rules 'ZhuiFan') -notmatch 'LocalSubnet')
$links = @("$env:ProgramData\Microsoft\Windows\Start Menu\Programs", "$env:APPDATA\Microsoft\Windows\Start Menu\Programs", [Environment]::GetFolderPath('Desktop'), "$env:PUBLIC\Desktop") | ForEach-Object { Get-ChildItem $_ -Filter *.lnk -ErrorAction SilentlyContinue } | ForEach-Object Name
Check '快捷方式' ($links -contains 'AY-Anime.lnk' -and $links -notcontains '追番助手.lnk') ($links -join ' ')
$auto = Until 25 { (Test-Path "$data\core.json") -and (Get-Process ay-core -ErrorAction SilentlyContinue) }
Check '装完后台自动接着运行' $auto
if (-not $auto) { Start-Process "$dir\ay-core.exe" -ArgumentList '--tray' }
$null = Until 20 { (Task) -and -not (RunKey).'AY-Anime' }
$k = Task
Check '开机自启已换成计划任务' ($k -and $k.Actions[0].Execute -eq "$dir\ay-core.exe" -and $k.Actions[0].Arguments -eq '--watch' -and $k.Triggers.Count -eq 2 -and -not (RunKey).'AY-Anime' -and -not (RunKey).ZhuiFan) "$($k.Actions[0].Execute) $($k.Actions[0].Arguments) $($k.State) 优先级 $($k.Settings.Priority)"
$st = Until 25 { Api state }
Check '在追的番还在' ($st.shows.name -contains $added) ($st.shows.name -join '、')
$cf = Api config
Check '设置还在' ($cf.config.root -eq $root -and $cf.config.seedRatio -eq 3.5 -and $cf.config.qb.user -eq 'admin' -and $cf.has.qbPass) "$($cf.config.root) $($cf.config.seedRatio)"
Check '密码仍加密' ((Get-Content "$data\config.json" -Raw) -match '"pass": "enc:')
Check '旧数据文件夹已搬走' (-not (Test-Path "$env:APPDATA\ZhuiFan"))
Get-Content "$data\ay-anime.log" -Encoding utf8 | Select-Object -Last 12 | Write-Host

Write-Host '==== 三、用界面走一遍 ===='
Run-UI 'upgrade' @('wait 欢迎使用', 'sleep 600', 'shot u0', 'click 主端', 'wait 下载到哪里', 'sleep 500', 'shot u1', 'click 继续', 'wait 连接 qBittorrent', 'sleep 400', 'shot u2', 'click 以后再说',
  'wait 接入 AI', 'click 从 280', 'wait 常用', 'sleep 500', 'shot u3', 'click 自定义接口', 'wait 读取模型', 'focus ai:key', 'type test-key-0123456789', 'focus ai:base', 'type http://127.0.0.1:18999/v1', 'click 读取模型', 'wait 能看图', 'click demo-vl-max', 'wait AI 已接入', 'wait 继续', 'click 继续',
  'wait 在另一台电脑', 'sleep 500', 'shot u4', 'click 开始使用', 'wait 最近更新', 'sleep 500', 'shot u5')
New-Item -ItemType Directory -Force "$root\2024-01\地下城吃货" | Out-Null
# 再加一个不会回应的 AI 排在最前面，看图时应自动换到后面那个。
$base = 'http://127.0.0.1:18999/v1'
Api ai/use @{ Provider = 'custom'; Base = $base; Model = 'demo-vl-silent'; Vision = $true } | Out-Null
Api ai/order @{ IDs = @((Api state).ais[1].id) } | Out-Null
Api config @{ config = @{ aiWait = 10 } } | Out-Null
Run-UI 'chat' @('click 添加番剧', 'wait 想追什么', "image $here\..\tools\fakeai\season.png", 'sleep 400', 'key Enter', 'wait 文件夹： 60', 'sleep 2500', 'shot v0', 'click 最近更新', 'wait 列在前一天', 'sleep 800', 'shot v5', 'click 我的追番', 'sleep 1500', 'shot v1', 'click FX', 'sleep 1500', 'shot v2',
  'click 设置', 'sleep 500', 'click 字幕', 'wait 字号', 'sleep 900', 'shot v3', 'click 来源', 'wait 黒ネズミたち', 'sleep 600', 'shot v6', 'scroll 1100', 'sleep 600', 'shot v7', 'click AI', 'wait 全部测一遍', 'sleep 600', 'shot v8', 'click 设备与访问', 'sleep 900', 'shot v4', 'mem')
Check '译名不同的文件夹已改名' ((Test-Path "$root\2024-01\迷宫饭") -and -not (Test-Path "$root\2024-01\地下城吃货"))
$ais = (Api state).ais
Check '没反应的 AI 已换到下一个' ($ais.Count -eq 2 -and $ais[0].model -eq 'demo-vl-silent' -and $ais[0].bad -and $ais[1].now) "$($ais[0].text)"
Check '没有的文件夹已建立' (Test-Path "$root\2022-07\莉可丽丝") ((Get-ChildItem $root -Directory -Recurse -Depth 1).Name -join '、')
$bad = @((Api sites) | Where-Object bad)
Write-Host "::notice title=资源站::共 $(@(Api sites).Count) 个，读不到 $($bad.Count) 个 $($bad.name -join '、')"

$themes = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize'
Set-ItemProperty $themes AppsUseLightTheme 0
Run-UI 'dark' @('wait 我的追番', 'sleep 1500', 'shot d0', 'click 我的追番', 'sleep 800', 'click FX', 'wait 字幕来源', 'sleep 800', 'shot d1', 'gone 不追了', 'click 更多', 'wait 不追了…', 'sleep 400', 'shot d3', 'click 不追了…', 'wait 以后的集不会再下载', 'sleep 400', 'shot d4', 'click 取消', 'gone 以后的集不会再下载', 'click 设置', 'click AI', 'sleep 1200', 'shot d2') @('--scale', '1.5')
Set-ItemProperty $themes AppsUseLightTheme 1

Write-Host '==== 四、连接端：另一份设置，自动找到主端并配对 ===='
$code = (Api pair/new @{}).code
$name = (Api session).name
$env:AY_DATA = "$out\client"
Run-UI 'client' @('wait 欢迎使用', 'click 连接端', "wait $name 15", 'sleep 500', 'shot x0', "click $name", 'wait 连接到', "type $code", 'key Enter', 'wait 我的追番', 'click 添加番剧', 'wait 本来就在追', 'sleep 1500', 'shot x1', 'click 设置', 'wait 关掉窗口后留在右下角', 'scroll 900', 'sleep 600', 'shot x2', 'click 登录 Windows 时就出现', 'sleep 500')
Check '连接端可以登录时出现' ((RunKey).'AY-Anime' -like '*ay-tray.exe*') (RunKey).'AY-Anime'
# 关掉连接端的窗口：界面退出，只剩右下角的小程序。
Start-Process $exe
$p = Until 20 { Get-Process AY-Anime -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } }
Start-Sleep 2
$p.CloseMainWindow() | Out-Null; Start-Sleep 2; Screen-Shot 'hint'
Check '连接端关窗后留在右下角' (-not (Get-Process AY-Anime -ErrorAction SilentlyContinue) -and @(Tray).Count -eq 1)
Start-Sleep 16
$q = Tray; $c0 = $q.TotalProcessorTime; Start-Sleep 4; $q.Refresh()
$own = (Get-Counter "\Process(ay-tray)\Working Set - Private").CounterSamples[0].CookedValue
Check '右下角的小程序占用很小' ($q.PrivateMemorySize64 -lt 4MB -and ($q.TotalProcessorTime - $c0).TotalMilliseconds -lt 20) "专用内存 $([math]::Round($q.PrivateMemorySize64/1MB,2)) MB，任务管理器显示 $([math]::Round($own/1MB,2)) MB，线程 $($q.Threads.Count)，4 秒内用了 CPU $(($q.TotalProcessorTime-$c0).TotalMilliseconds) 毫秒"
# 主端停了一会儿，回来时有一集可以看了：图标自己连回去，并弹通知。
$seen = "$out\client\news.txt"
Check '图标连上了主端' ((Get-Content $seen -ErrorAction SilentlyContinue) -match ' 0$') (Get-Content $seen -ErrorAction SilentlyContinue)
Allow-Toast
$id = (Api state).shows[0].id
$old = Get-Process ay-core; Stop-Process $old -Force; $null = $old.WaitForExit(5000)
$s = [IO.File]::ReadAllText("$data\state.json")
# 顺便放进两集已经下好的，后面检查“已观看”。
$now = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$eps = (90, 91 | ForEach-Object { "`"$_`":{`"n`":$_,`"state`":`"done`",`"added`":`"$now`",`"born`":`"$now`",`"doneAt`":`"$now`",`"progress`":1,`"sub`":{`"state`":`"hard`"}}" }) -join ','
$s = ([regex]'"eps":\{').Replace($s, ('"eps":{' + $eps + ','), 1).Replace("$eps,}", "$eps}")
[IO.File]::WriteAllText("$data\state.json", $s.Replace('"news":null', "`"news`":[{`"id`":1,`"time`":`"2027-01-01T12:00:00Z`",`"show`":`"$id`",`"n`":12}]"))
Start-Process "$dir\ay-core.exe" -ArgumentList '--tray'; $null = Until 20 { Api state }
$sw = [Diagnostics.Stopwatch]::StartNew()
$ok = Until 60 { (Get-Content $seen) -match ' 1$' }; Start-Sleep -Milliseconds 1200; Screen-Shot 'toast'
Check '有新集时弹通知' ($ok) "$([math]::Round($sw.Elapsed.TotalSeconds)) 秒后，$(Get-Content $seen)"
Start-Sleep 14
$q = Tray; $c0 = $q.TotalProcessorTime; Start-Sleep 4; $q.Refresh()
Check '弹过通知后占用仍然很小' ($q.PrivateMemorySize64 -lt 4MB -and ($q.TotalProcessorTime - $c0).TotalMilliseconds -lt 20) "专用内存 $([math]::Round($q.PrivateMemorySize64/1MB,2)) MB，开到现在一共用了 CPU $([math]::Round($q.TotalProcessorTime.TotalMilliseconds)) 毫秒"
$sw = [Diagnostics.Stopwatch]::StartNew()
[Win]::PostMessageW([Win]::FindWindowW('AYAnimeTray', [NullString]::Value), 0x8001, [IntPtr]::Zero, [IntPtr]0x400) | Out-Null
$p = Until 15 { Get-Process AY-Anime -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } }
Check '点图标能再打开' ($p) "$($sw.ElapsedMilliseconds) 毫秒"
if ($p) { Start-Sleep 2; $p.CloseMainWindow() | Out-Null; Start-Sleep 2 }
# 界面开着、停在别的页面时点通知，会转到“最近更新”。
$job = Start-ThreadJob { Start-Sleep 9; [Win]::PostMessageW([Win]::FindWindowW('AYAnimeTray', [NullString]::Value), 0x8001, [IntPtr]::Zero, [IntPtr]0x405) }
Run-UI 'jump' @('click 设置', 'wait 关掉窗口后留在右下角', 'scroll 900', 'sleep 500', 'shot x3', 'wait 列在前一天 30')
Remove-Job $job -Force
Run-UI 'stay' @('click 设置', 'wait 关掉窗口后留在右下角', 'scroll 900', 'sleep 500', 'click 关掉窗口后留在右下角', 'sleep 800')
Check '可以改成关窗就退出' (-not (Tray) -and -not (RunKey).'AY-Anime') "$(@(Tray).Count) $((RunKey).'AY-Anime')"
Run-UI 'seen' @('wait 没看的', 'rclick 第 90-91 集', 'wait 2 集都已观看', 'sleep 500', 'shot s0', 'click 看到第 90 集', 'wait 已标为看过', 'rclick 第 91 集', 'click 已观看第 91 集', 'wait 都看完了', 'sleep 600', 'shot s1', 'click 全部', 'wait 看过了', 'click 等更新', 'sleep 800', 'shot s2')
Check '在连接端标的“已观看”存到了主端' (@((Api state).shows.eps | Where-Object seen).Count -eq 2) "$(@((Api state).shows.eps | Where-Object seen).label -join ',')"
Remove-Item Env:AY_DATA
Check '设备列表里有这台' (@(Api devices).Count -ge 1) (@(Api devices).name -join '、')

Write-Host '==== 五、真实窗口 ===='
Start-Process $exe
$p = Until 20 { Get-Process AY-Anime -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } }
Start-Sleep 5
$p.Refresh()
Check '窗口标题' ($p.MainWindowTitle -eq 'AY-Anime') $p.MainWindowTitle
$r = New-Object Win+R; [Win]::GetWindowRect($p.MainWindowHandle, [ref]$r) | Out-Null
$a = [System.Windows.Forms.Screen]::PrimaryScreen.WorkingArea
Check '窗口完整显示' ($r.L -ge $a.Left -and $r.T -ge $a.Top -and $r.Rt -le $a.Right -and $r.B -le $a.Bottom) "$($r.L),$($r.T)-$($r.Rt),$($r.B) / $a"
Screen-Shot 'window'
function Hit($x, $y) { [Win]::SendMessageW($p.MainWindowHandle, 0x84, [IntPtr]::Zero, [IntPtr](($y -shl 16) -bor ($x -band 0xffff))).ToInt64() }
Check '最大化按钮支持贴靠布局' ((Hit ($r.Rt - 69) ($r.T + 20)) -eq 9) "$(Hit ($r.Rt - 69) ($r.T + 20))"
Check '标题栏可以拖动' ((Hit ([int](($r.L + $r.Rt) / 2)) ($r.T + 14)) -eq 2)
Check '边缘可以调整大小' ((Hit ($r.Rt - 2) ($r.B - 2)) -eq 17)
[Win]::SendMessageW($p.MainWindowHandle, 0x112, [IntPtr]0xF030, [IntPtr]::Zero) | Out-Null
Start-Sleep 2; Screen-Shot 'maximized'
[Win]::GetWindowRect($p.MainWindowHandle, [ref]$r) | Out-Null
Write-Host "最大化后：$($r.L),$($r.T)-$($r.Rt),$($r.B)"
[Win]::SendMessageW($p.MainWindowHandle, 0x112, [IntPtr]0xF120, [IntPtr]::Zero) | Out-Null
Start-Sleep 20
foreach ($n in 'AY-Anime', 'ay-core') { $q = Get-Process $n; $c0 = $q.TotalProcessorTime; Start-Sleep 5; $q.Refresh(); Write-Host "::notice title=占用 $n::$n 专用内存 $([math]::Round($q.PrivateMemorySize64/1MB,1)) MB，工作集 $([math]::Round($q.WorkingSet64/1MB,1)) MB，5 秒内用了 CPU $([math]::Round(($q.TotalProcessorTime-$c0).TotalMilliseconds)) 毫秒" }
Start-Process $exe; Start-Sleep 3
Check '只开一个窗口' (@(Get-Process AY-Anime).Count -eq 1)
$p.CloseMainWindow() | Out-Null; Start-Sleep 3
Check '关窗后界面退出、后台继续' (-not (Get-Process AY-Anime -ErrorAction SilentlyContinue) -and (Get-Process ay-core -ErrorAction SilentlyContinue))

Write-Host '==== 后台程序意外停掉 ===='
# 平时 5 分钟看一次，这里改成 1 分钟，免得等太久。
Register-ScheduledTask -TaskName AY-Anime -Xml ((Export-ScheduledTask -TaskName AY-Anime) -replace 'PT5M', 'PT1M') -Force | Out-Null
$old = Get-Process ay-core; Stop-Process $old -Force; $null = $old.WaitForExit(5000)
$sw = [Diagnostics.Stopwatch]::StartNew()
$q = Until 75 { Get-Process ay-core -ErrorAction SilentlyContinue | Where-Object Id -ne $old.Id }
Check '后台意外停掉后自己恢复' ($q) "$([math]::Round($sw.Elapsed.TotalSeconds)) 秒"
if ($q) { Start-Sleep 1; $q.Refresh(); Check '恢复后优先级正常' ($q.PriorityClass -eq 'Normal') "$($q.PriorityClass)"; $null = Until 20 { Api state } }
else { Get-ScheduledTaskInfo AY-Anime | Out-String | Write-Host; Start-Process "$dir\ay-core.exe" -ArgumentList '--tray'; $null = Until 20 { Api state } }
# 在设置里关掉再打开开机自启，正在运行的后台不受影响。
$id = (Get-Process ay-core -ErrorAction SilentlyContinue).Id
Api config @{ config = @{}; autostart = $false } | Out-Null; Start-Sleep 2
$off = -not (Task) -and (Api config).autostart -eq $false
Api config @{ config = @{}; autostart = $true } | Out-Null; Start-Sleep 1
$cf = Api config
Check '开关开机自启不影响正在运行的后台' ($off -and (Task) -and $cf.autostart -and $cf.guard -and $id -and (Get-Process ay-core -ErrorAction SilentlyContinue).Id -eq $id) "$off $($cf.autostart) $($cf.guard)"
# 用户自己在托盘里退出的，不再拉起来；手动打开后恢复正常。
[Win]::PostMessageW([Win]::FindWindowW('SystrayClass', [NullString]::Value), 0x111, [IntPtr]5, [IntPtr]::Zero) | Out-Null
$gone = Until 15 { -not (Get-Process ay-core -ErrorAction SilentlyContinue) }
Start-ScheduledTask AY-Anime; Start-Sleep 5
Check '自己退出的不会被拉起来' ($gone -and -not (Get-Process ay-core -ErrorAction SilentlyContinue))
Start-Process "$dir\ay-core.exe" -ArgumentList '--tray'; $null = Until 20 { Api state }
Check '手动打开后不再记着退出' (-not (Test-Path 'HKCU:\Software\AY-Anime-Quit'))
# 没有管理员权限的账号也要能打开开机自启：换一个普通账号，直接运行程序。
$null = Start-Process "$dir\ay-core.exe" -ArgumentList '--autostart', 'off' -Wait
$sec = ConvertTo-SecureString "Ay-$([guid]::NewGuid().ToString('N').Substring(0, 16))!" -AsPlainText -Force
$u = New-LocalUser ayplain -Password $sec; Add-LocalGroupMember -SID S-1-5-32-545 -Member $u -ErrorAction SilentlyContinue
$d = "$env:PUBLIC\ayplain"; New-Item -ItemType Directory -Force $d | Out-Null; icacls $d /grant '*S-1-1-0:(OI)(CI)F' | Out-Null
$tmp = $env:TEMP, $env:TMP; $env:TEMP = $env:TMP = $d
function Plain($a) {
  $q = Start-Process "$dir\ay-core.exe" -ArgumentList '--autostart', $a -Credential (New-Object PSCredential 'ayplain', $sec) -WorkingDirectory $d -PassThru
  $null = $q.Handle; $null = $q.WaitForExit(20000); $q.ExitCode
}
$c = Plain 'on'; $t = Get-ScheduledTask AY-Anime -ErrorAction SilentlyContinue
Check '不用管理员也能建开机启动任务' ($c -eq 0 -and $t.Triggers.Count -eq 2 -and $t.Principal.UserId -like '*ayplain') "退出码 $c，$($t.Principal.UserId)，触发 $($t.Triggers.Count) 个"
$c = Plain 'off'
Check '不用管理员也能关掉' ($c -eq 4 -and -not (Get-ScheduledTask AY-Anime -ErrorAction SilentlyContinue)) "退出码 $c"
$env:TEMP, $env:TMP = $tmp
Remove-Item $d -Recurse -Force -ErrorAction SilentlyContinue; Remove-LocalUser ayplain
$null = Start-Process "$dir\ay-core.exe" -ArgumentList '--autostart', 'on' -Wait
Check '开机自启已恢复' (Task)

Write-Host '==== 六、覆盖安装和卸载 ===='
Start-Process "$dir\ay-tray.exe"; $null = Until 5 { Tray }
Start-Process $Setup -ArgumentList '/S' -Wait
Check '覆盖安装后后台接着运行' (Until 25 { (Get-Process ay-core -ErrorAction SilentlyContinue) -and (Api state).shows.Count -ge 1 })
Check '覆盖安装后图标还在' (Until 15 { Tray })
Copy-Item "$data\ay-anime.log" $out
Start-Process "$dir\uninstall.exe" -ArgumentList '/S' -Wait; Start-Sleep 6
Check '卸载' (-not (Test-Path $dir) -and -not (RunKey).'AY-Anime' -and -not (Task) -and -not (Tray) -and (Rules 'AY-Anime') -notmatch 'LocalSubnet')
Check '卸载保留设置' (Test-Path "$data\config.json")

Write-Host '==== 七、全新安装 ===='
Move-Item $data "$out\old-data"
Start-Process $Setup -ArgumentList '/S' -Wait; Start-Sleep 3
Check '没选用途前不启动后台' (-not (Get-Process ay-core -ErrorAction SilentlyContinue))
Run-UI 'fresh' @('wait 欢迎使用', 'click 主端', 'wait 下载到哪里 40', 'sleep 1500', 'shot f1')
Check '界面启动了后台' (Get-Process ay-core -ErrorAction SilentlyContinue)
Check '主端默认开机自启' (Until 10 { Task }) "$((Task).State)"
Run-UI 'switch' @('wait 最近更新', 'click 设置', 'click 设备与访问', 'click 更改用途…', 'wait 欢迎使用', 'click 连接端', 'wait 改成连接端？', 'sleep 300', 'shot f2', 'click 改成连接端', 'wait 选择主端', 'wait 正在找家里的主端', 'sleep 500')
Check '改成连接端后后台停下' (-not (Get-Process ay-core -ErrorAction SilentlyContinue) -and -not (RunKey).'AY-Anime' -and -not (Task))

Write-Host '==== 八、从 2.0 升级 ===='
Start-Process "$dir\uninstall.exe" -ArgumentList '/S' -Wait; Start-Sleep 6
if (Test-Path $data) { Move-Item $data "$out\fresh-data" }
Start-Process $Setup20 -ArgumentList '/S' -Wait
Start-Process "$dir\ay-core.exe" -ArgumentList '--tray'
$v = Until 25 { (Api session).version }
Check '装好 2.0' ($v -eq '2.0.0') $v
Api config @{ config = @{ root = $root; order = @('CR', 'B-Global', '字幕组', 'Baha'); sites = @('AnimeGarden', 'Nyaa'); groups = @('喵萌奶茶屋', 'LoliHouse'); waitHours = 4 } } | Out-Null
Api ai/use @{ Provider = 'custom'; Base = 'http://127.0.0.1:18999/v1'; Key = 'test-key-0123456789'; Model = 'demo-chat-pro' } | Out-Null
$name20 = $null
foreach ($i in 1..3) { try { $name20 = (Api add @{ ID = 622288; Typed = 'FX 战士久留美' }).name; break } catch { Write-Host $_; Start-Sleep 3 } }
Start-Sleep 2
$was = Pink $exe
Start-Process $Setup -ArgumentList '/S' -Wait
$v = Until 30 { $x = (Api session).version; if ($x -ne '2.0.0') { $x } }
Check '2.0 直接装新版' ($v) $v
$n = 'AY-Anime.exe', 'ay-core.exe', 'ay-tray.exe', 'uninstall.exe' | ForEach-Object { Pink "$dir\$_" }
Check '图标都换成新的' ($was -eq 0 -and @($n | Where-Object { $_ -lt 10 }).Count -eq 0) "旧版 $was，新版 $($n -join ' ')"
$cf = (Api config).config
Check '2.0 的设置还在' ($cf.root -eq $root -and $cf.waitHours -eq 4 -and ($cf.order -join ',') -eq 'CR,B-Global,字幕组,Baha' -and ($cf.groups -join ',') -eq '喵萌奶茶屋,LoliHouse') "$($cf.order -join ',')"
Check '关掉的资源站仍然关着，新的站已打开' ((@($cf.sitesOff) | Sort-Object) -join ',' -eq ((@('AniBT', '蜜柑计划') | Sort-Object) -join ',') -and @((Api sites) | Where-Object on).Count -eq 9) ($cf.sitesOff -join ',')
Check '2.0 在追的番还在' ($name20 -and (Api state).shows.name -contains $name20) $name20
$t = Api test/ai @{}
Check '2.0 接入的 AI 还能用' ((Api state).ais.model -eq 'demo-chat-pro' -and $t.count -eq 1 -and @($t.bad).Count -eq 0) "$((Api state).ais.model) $($t.bad)"
$g = Api ai/chatgpt/start @{}
Check '能发起 ChatGPT 登录' ($g.url -like 'https://auth.openai.com/api/accounts/authorize?*redirect_uri=http%3A%2F%2F127.0.0.1%3A*%2Fauth%2Fcallback*' -and $g.login) ''
$w = Invoke-WebRequest "http://127.0.0.1:$((Core).port)/auth/callback?state=x&code=y" -UseBasicParsing -TimeoutSec 20
Check '来路不明的登录结果不接受' ($w.StatusCode -eq 200 -and $w.Content -like '*没有登录成功*' -and @((Api state).accounts).Count -eq 0) ''

Write-Host '==== 九、从 2.5.2 换成新版（版本号变小） ===='
$new = (Get-Item $exe).VersionInfo.ProductVersion -replace '^(\d+\.\d+\.\d+).*', '$1'
Start-Process $Setup25 -ArgumentList '/S' -Wait
$v = Until 30 { $x = (Api session).version; if ($x -eq '2.5.2') { $x } }
Check '装好 2.5.2' ($v -eq '2.5.2' -and (Listed).DisplayVersion -eq '2.5.2') $v
$cf = (Api config).config; $cf.waitHours = 7
Api config @{ config = $cf } | Out-Null
$was = Api state
$task = [bool](Task)
Start-Process $Setup -ArgumentList '/S' -Wait
$v = Until 30 { $x = (Api session).version; if ($x -ne '2.5.2') { $x } }
$e = 'AY-Anime.exe', 'ay-core.exe', 'ay-tray.exe' | ForEach-Object { (Get-Item "$dir\$_").VersionInfo.ProductVersion -replace '^(\d+\.\d+\.\d+).*', '$1' }
Check '2.5.2 直接换成新版' ($v -and $v -eq $new -and (Listed).DisplayVersion -eq $new -and @($e | Where-Object { $_ -ne $new }).Count -eq 0) "$v，程序文件 $($e -join ' ')"
$now = Api state
Check '2.5.2 的设置、追番和 AI 都在' ((Api config).config.waitHours -eq 7 -and @($now.shows).Count -ge 1 -and (@($now.shows.name) -join ',') -eq (@($was.shows.name) -join ',') -and $now.ais.model -eq 'demo-chat-pro') "$(@($now.shows.name) -join ',') $($now.ais.model)"
Check '开机自启和换之前一样' ([bool](Task) -eq $task) "$task → $([bool](Task))"
Check '附带开源组件的许可' ((Get-Content "$dir\licenses.txt" -Raw -Encoding utf8) -like '*OpenCC 词典*') ''
Get-Content "$data\ay-anime.log" -Encoding utf8 | Select-Object -Last 10 | Write-Host
Start-Process "$dir\uninstall.exe" -ArgumentList '/S' -Wait; Start-Sleep 6
Check '最后能卸载干净' (-not (Test-Path $dir)) ''
Stop-Process $fake -Force
if ($failed) { exit 1 }
exit 0

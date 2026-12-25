# 用真实的 qBittorrent 增强版跑端到端测试：一个下载，一个做种。
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force e2e | Out-Null
$rel = gh api repos/c0re100/qBittorrent-Enhanced-Edition/releases/latest | ConvertFrom-Json
$rel.assets.name | Where-Object { $_ -like '*.exe' } | Write-Host
$asset = $rel.assets | Where-Object { $_.name -match 'x64.*setup\.exe$' -and $_.name -notmatch 'arm|lt20' } | Select-Object -First 1
if (-not $asset) { throw '没有找到 x64 安装包' }
Write-Host "::notice title=qBittorrent 增强版::$($rel.tag_name) $($asset.name)"
Invoke-WebRequest $asset.browser_download_url -OutFile e2e\qb-setup.exe
Start-Process e2e\qb-setup.exe -ArgumentList '/S' -Wait
$qb = @("$env:ProgramFiles\qBittorrent\qbittorrent.exe", "${env:ProgramFiles(x86)}\qBittorrent\qbittorrent.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $qb) { throw 'qBittorrent 没有装上' }
# 密码 testpass
$salt = [byte[]](1..16)
$key = [System.Security.Cryptography.Rfc2898DeriveBytes]::new('testpass', $salt, 100000, 'SHA512').GetBytes(64)
$hash = [Convert]::ToBase64String($salt) + ':' + [Convert]::ToBase64String($key)
function StartQB($name, $web, $bt) {
  $d = "$PWD\e2e\$name"
  New-Item -ItemType Directory -Force "$d\qBittorrent\config", "$d\dl" | Out-Null
  @"
[BitTorrent]
Session\DefaultSavePath=$($d.Replace('\', '/'))/dl
Session\Port=$bt
Session\BTProtocol=TCP
Session\DHTEnabled=false
Session\PeXEnabled=false
Session\QueueingSystemEnabled=false
[LegalNotice]
Accepted=true
[Preferences]
WebUI\Enabled=true
WebUI\Address=127.0.0.1
WebUI\Port=$web
WebUI\Username=admin
WebUI\Password_PBKDF2="@ByteArray($hash)"
WebUI\LocalHostAuth=true
"@ | Set-Content "$d\qBittorrent\config\qBittorrent.ini" -Encoding utf8NoBOM
  Start-Process $qb -ArgumentList "--profile=`"$d`"", '--confirm-legal-notice'
  foreach ($i in 1..60) {
    try { $r = Invoke-WebRequest "http://127.0.0.1:$web/" -SkipHttpErrorCheck -TimeoutSec 2; return } catch { Start-Sleep -Milliseconds 500 }
  }
  throw "$name 没有启动"
}
StartQB a 18080 26881
StartQB b 18081 26882
$env:QB_A = '127.0.0.1:18080'; $env:QB_B = '127.0.0.1:18081'; $env:QB_PORT_B = '26882'
$env:QB_URL = '127.0.0.1:18080'; $env:QB_PASS = 'testpass'; $env:QB_DIR = "$PWD\e2e\a\dl"
go test -count=1 -v ./internal/qbit
$a = $LASTEXITCODE
go test -count=1 -v -run EndToEnd ./internal/engine
$b = $LASTEXITCODE
Stop-Process -Name qbittorrent -Force
Start-Sleep 2
$env:QB_START = '1'
go test -count=1 -v ./internal/desktop
$c = $LASTEXITCODE
Stop-Process -Name qbittorrent -Force -ErrorAction SilentlyContinue
if ($a -ne 0 -or $b -ne 0 -or $c -ne 0) { exit 1 }

# 临时：看看没有管理员权限的账号能建哪些计划任务。
$ErrorActionPreference = 'Continue'
$f = New-Object -ComObject Schedule.Service; $f.Connect()
Write-Host "根文件夹权限：$($f.GetFolder('\').GetSecurityDescriptor(7))"
Write-Host "文件夹：$((Get-Acl C:\Windows\System32\Tasks).Sddl)"
$sec = ConvertTo-SecureString "Ay-$([guid]::NewGuid().ToString('N').Substring(0, 16))!" -AsPlainText -Force
$u = New-LocalUser ayplain -Password $sec; Add-LocalGroupMember -SID S-1-5-32-545 -Member $u -ErrorAction SilentlyContinue
$cred = New-Object PSCredential 'ayplain', $sec
$d = "$env:PUBLIC\ayprobe"; New-Item -ItemType Directory -Force $d | Out-Null; icacls $d /grant '*S-1-1-0:(OI)(CI)F' | Out-Null
Copy-Item ay-core.exe $d
$env:TEMP = $d; $env:TMP = $d
function AsPlain($name, $file, $a) {
  $q = Start-Process $file -ArgumentList $a -Credential $cred -WorkingDirectory $d -PassThru -RedirectStandardOutput "$d\o.txt" -RedirectStandardError "$d\e.txt"
  $null = $q.Handle; $null = $q.WaitForExit(20000)
  Write-Host "[$name] 退出码 $($q.ExitCode) | $(Get-Content "$d\o.txt" -Raw) | $(Get-Content "$d\e.txt" -Raw -Encoding utf8)"
}
AsPlain '身份' 'whoami.exe' @('/user', '/groups')
AsPlain '命令行按分钟' 'schtasks.exe' @('/create', '/f', '/tn', 'p1', '/sc', 'minute', '/mo', '5', '/tr', 'notepad.exe')
AsPlain '命令行登录时' 'schtasks.exe' @('/create', '/f', '/tn', 'p2', '/sc', 'onlogon', '/tr', 'notepad.exe')
AsPlain '程序自己建' "$d\ay-core.exe" @('--autostart', 'on')
$t = Get-ScheduledTask AY-Anime -ErrorAction SilentlyContinue
Write-Host "任务：$($t.State) 触发 $($t.Triggers.Count) $($t.Triggers | ForEach-Object { $_.CimClass.CimClassName }) $($t.Principal.UserId)"
AsPlain '再开一次' "$d\ay-core.exe" @('--autostart', 'on')
AsPlain '关掉' "$d\ay-core.exe" @('--autostart', 'off')
Write-Host "关掉后：$(@(Get-ScheduledTask AY-Anime -ErrorAction SilentlyContinue).Count)"
# 同一个管理员账号，但去掉管理员权限，和平时双击打开程序一样。
Set-Content "$d\r.cmd" "`"$d\ay-core.exe`" --autostart on 2> `"$d\r.txt`"`r`necho code %errorlevel% >> `"$d\r.txt`"`r`nwhoami /groups >> `"$d\r.txt`"" -Encoding ascii
runas /trustlevel:0x20000 "cmd /c $d\r.cmd"; Start-Sleep 8
Get-Content "$d\r.txt" -Encoding utf8 | Write-Host
$t = Get-ScheduledTask AY-Anime -ErrorAction SilentlyContinue
Write-Host "任务：$($t.State) 触发 $($t.Triggers.Count) $($t.Triggers | ForEach-Object { $_.CimClass.CimClassName }) $($t.Principal.UserId)"
exit 0

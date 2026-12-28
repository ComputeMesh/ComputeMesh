# Adds a Windows computer to ComputeMesh. The agent runs inside WSL2, Windows'
# built-in Linux, using the same installer as any Linux machine.
# Usage: & ([scriptblock]::Create((irm SERVER/install.ps1))) SERVER TOKEN [agent options]
param(
  [Parameter(Mandatory)][string]$Server,
  [Parameter(Mandatory)][string]$Token,
  [Parameter(ValueFromRemainingArguments)][string[]]$More
)
$ErrorActionPreference = 'Stop'
$env:WSL_UTF8 = '1'
$distro = 'Ubuntu'

# These reach a Linux shell, so only plain characters are accepted.
if ($Server -notmatch '^https?://[A-Za-z0-9.\-]+(:\d+)?$') { throw "That does not look like a server address: $Server" }
foreach ($word in @($Token) + @($More)) {
  if ($word -and $word -notmatch '^[A-Za-z0-9_.:\-]+$') { throw "Unexpected option: $word" }
}

if (-not (Get-Command wsl.exe -ErrorAction SilentlyContinue)) {
  throw 'WSL is not available. It needs Windows 10 version 2004 or later, or Windows 11.'
}
if (@(wsl.exe --list --quiet) -notcontains $distro) {
  Write-Host "Installing $distro in WSL. Windows may ask for permission or a restart."
  wsl.exe --install -d $distro
  Write-Host "When $distro has asked you for a user name and password, run this command again."
  return
}

# The agent runs as a service, which needs systemd.
wsl.exe -d $distro -- sh -c 'test -d /run/systemd/system'
if ($LASTEXITCODE -ne 0) {
  wsl.exe -d $distro -u root -- sh -c 'if grep -q "^\[boot\]" /etc/wsl.conf 2>/dev/null; then sed -i "/^\[boot\]/a systemd=true" /etc/wsl.conf; else printf "\n[boot]\nsystemd=true\n" >> /etc/wsl.conf; fi'
  wsl.exe --terminate $distro
}

$options = (@($Server, $Token) + @($More) | Where-Object { $_ }) -join ' '
wsl.exe -d $distro -- sh -c "curl -fsSL $Server/install.sh | sh -s -- $options"
if ($LASTEXITCODE -ne 0) { throw 'The installation inside WSL did not finish.' }

# WSL stops when nothing uses it, so keep it running from each sign-in.
$action = New-ScheduledTaskAction -Execute 'conhost.exe' -Argument "--headless wsl.exe -d $distro --exec sleep infinity"
$trigger = New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName 'ComputeMesh' -Action $action -Trigger $trigger -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName 'ComputeMesh'
Write-Host 'Done. This computer stays connected while you are signed in to Windows.'
Write-Host 'To stop sharing: remove the machine in ComputeMesh, then run: Unregister-ScheduledTask ComputeMesh'

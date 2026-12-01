# Windows: run once in an elevated PowerShell from the folder holding beacon.ps1.
# Copies the agent to C:\ProgramData\beacon and runs it every 5 minutes as SYSTEM.
# Put BEACON_URL and BEACON_TOKEN in C:\ProgramData\beacon\beacon.conf.
$dir = "$env:ProgramData\beacon"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
Copy-Item -Force .\beacon.ps1 $dir
icacls $dir /inheritance:r /grant:r "SYSTEM:(OI)(CI)F" "Administrators:(OI)(CI)F" | Out-Null
$action  = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$dir\beacon.ps1`""
$trigger = New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5)
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Minutes 2)
Register-ScheduledTask -TaskName 'beacon' -Action $action -Trigger $trigger -Settings $settings -User 'SYSTEM' -RunLevel Highest -Force

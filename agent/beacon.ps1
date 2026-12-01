<#
beacon.ps1 - report this Windows machine's stats and warnings to the beacon hub.

Same wire format as beacon.sh: plain key=value lines (disk=, gpu= and warn= may repeat),
POSTed as text/plain. Works in Windows PowerShell 5.1 (built into Windows 10/11) and PowerShell 7.

Usage:
  powershell -ExecutionPolicy Bypass -File beacon.ps1         collect and send
  powershell -ExecutionPolicy Bypass -File beacon.ps1 -DryRun collect and print only

Config: environment variables, or key=value lines in $env:ProgramData\beacon\beacon.conf
or $HOME\.beacon.conf:
  BEACON_URL=http://hub.example:8080
  BEACON_TOKEN=shared-secret
  BEACON_NAME=override-hostname   (optional)
  BEACON_SLOW=1                   (optional: also count pending Windows updates; slow)
#>
param([switch]$DryRun)

$ErrorActionPreference = 'SilentlyContinue'
$BeaconVersion = 1

$conf = @{}
foreach ($f in @("$env:ProgramData\beacon\beacon.conf", "$HOME\.beacon.conf")) {
    if (Test-Path $f) {
        foreach ($line in Get-Content $f) {
            if ($line -match '^\s*([A-Z_]+)\s*=\s*(.*?)\s*$') { $conf[$Matches[1]] = $Matches[2].Trim('"', "'") }
        }
    }
}
function Get-Setting($name) {
    $v = [Environment]::GetEnvironmentVariable($name)
    if ($v) { return $v }
    return $conf[$name]
}

$out = New-Object System.Collections.Generic.List[string]
function Emit($key, $value) {
    if ($null -eq $value) { return }
    $v = ("$value" -replace '[\r\n=]', ' ' -replace '\s+', ' ').Trim()
    if ($v -ne '') { $out.Add("$key=$v") }
}
function Warn($check, $message) { Emit 'warn' "${check}: $message" }

$os  = Get-CimInstance Win32_OperatingSystem
$cs  = Get-CimInstance Win32_ComputerSystem
$cpu = @(Get-CimInstance Win32_Processor)

$name = Get-Setting 'BEACON_NAME'
if (-not $name) { $name = $env:COMPUTERNAME }

Emit 'agent_version' $BeaconVersion
Emit 'host' $name
Emit 'os' 'Windows'
Emit 'os_pretty' ("$($os.Caption) $($os.DisplayVersion)").Trim()
Emit 'kernel' $os.Version
Emit 'arch' $env:PROCESSOR_ARCHITECTURE
Emit 'powershell' $PSVersionTable.PSVersion.ToString()
Emit 'model' "$($cs.Manufacturer) $($cs.Model)"
Emit 'cpu_model' $cpu[0].Name
Emit 'cpus' ($cpu | Measure-Object NumberOfLogicalProcessors -Sum).Sum
Emit 'uptime_s' ([int]((Get-Date) - $os.LastBootUpTime).TotalSeconds)
Emit 'cpu_pct' ([int]($cpu | Measure-Object LoadPercentage -Average).Average)

# Memory (CIM reports KB)
$memTotal = [int64]$os.TotalVisibleMemorySize
$memUsed  = $memTotal - [int64]$os.FreePhysicalMemory
Emit 'mem_total_kb' $memTotal
Emit 'mem_used_kb' $memUsed
if ($memTotal -gt 0 -and ($memUsed * 100 / $memTotal) -ge 95) { Warn 'memory' "$([int]($memUsed * 100 / $memTotal))% of RAM in use" }
$pf = @(Get-CimInstance Win32_PageFileUsage)
if ($pf.Count -gt 0) {
    Emit 'swap_total_kb' ((($pf | Measure-Object AllocatedBaseSize -Sum).Sum) * 1024)
    Emit 'swap_used_kb'  ((($pf | Measure-Object CurrentUsage -Sum).Sum) * 1024)
}

# Fixed disks -> disk=mount|size_kb|used_kb|pct
foreach ($d in Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3') {
    if (-not $d.Size) { continue }
    $size = [int64]($d.Size / 1024)
    $used = [int64](($d.Size - $d.FreeSpace) / 1024)
    $pct  = [int]($used * 100 / $size)
    Emit 'disk' "$($d.DeviceID)|$size|$used|$pct"
    if ($pct -ge 90) { Warn 'disk' "$($d.DeviceID) is $pct% full" }
}

# Physical disk health (Storage module, Windows 8+)
foreach ($pd in Get-PhysicalDisk) {
    if ($pd.HealthStatus -and $pd.HealthStatus -ne 'Healthy') {
        Warn 'smart' "$($pd.FriendlyName): $($pd.HealthStatus) $($pd.OperationalStatus)"
    }
}

# GPUs: NVIDIA detail when nvidia-smi exists, otherwise just the adapter names
$smi = (Get-Command nvidia-smi.exe).Source
if (-not $smi -and (Test-Path "$env:SystemRoot\System32\nvidia-smi.exe")) { $smi = "$env:SystemRoot\System32\nvidia-smi.exe" }
if ($smi) {
    $rows = & $smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,driver_version --format=csv,noheader,nounits 2>&1
    if ($LASTEXITCODE -eq 0) {
        foreach ($r in $rows) {
            $c = $r -split ',\s*'
            Emit 'gpu' "$($c[0])|$($c[1])|$($c[2])|$($c[3])|$($c[4])|$($c[5])"
            Emit 'gpu_driver' $c[6]
            if ([int]$c[5] -ge 85) { Warn 'gpu' "GPU $($c[0]) ($($c[1])) at $($c[5])C" }
        }
    } else {
        Warn 'nvidia' "nvidia-smi failed: $($rows | Select-Object -First 1)"
    }
} else {
    Emit 'gpu_model' ((Get-CimInstance Win32_VideoController | ForEach-Object Name) -join ', ')
}
foreach ($vc in Get-CimInstance Win32_VideoController) {
    if ($vc.ConfigManagerErrorCode -ne 0) { Warn 'gpu' "$($vc.Name): device error code $($vc.ConfigManagerErrorCode)" }
}

# Reboot pending
$rebootKeys = @(
    'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending',
    'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired'
)
foreach ($k in $rebootKeys) { if (Test-Path $k) { Warn 'reboot' 'reboot required (Windows Update / servicing)'; break } }

# Defender
$mp = Get-MpComputerStatus
if ($mp) {
    if (-not $mp.RealTimeProtectionEnabled) { Warn 'security' 'Defender real-time protection is off' }
    if ($mp.AntivirusSignatureAge -gt 7) { Warn 'security' "Defender signatures are $($mp.AntivirusSignatureAge) days old" }
}

# Automatic services that aren't running (minus ones that normally stop on their own)
$quiet = 'gupdate|edgeupdate|MicrosoftEdgeElevationService|sppsvc|RemoteRegistry|MapsBroker|tiledatamodelsvc|wuauserv|TrustedInstaller|BITS|DoSvc|UsoSvc|WaaSMedicSvc|CDPSvc|GoogleUpdater|ShellHWDetection|sedsvc|WbioSrvc|clr_optimization'
$stopped = Get-CimInstance Win32_Service -Filter "StartMode='Auto' AND State<>'Running'" |
    Where-Object { $_.Name -notmatch $quiet } | ForEach-Object Name
if ($stopped) { Warn 'services' "automatic services not running: $($stopped -join ' ')" }

# Critical events in the last 24 hours (e.g. Kernel-Power 41 = unexpected shutdown)
$crit = @(Get-WinEvent -FilterHashtable @{ LogName = 'System'; Level = 1; StartTime = (Get-Date).AddDays(-1) } -MaxEvents 20)
if ($crit.Count -gt 0) {
    $ids = ($crit | Group-Object { "$($_.ProviderName) $($_.Id)" } | ForEach-Object { "$($_.Name) x$($_.Count)" }) -join ', '
    Warn 'events' "critical System events in 24h: $ids"
}

# Battery (laptops)
$bat = Get-CimInstance Win32_Battery
if ($bat) {
    Emit 'battery_pct' $bat.EstimatedChargeRemaining
    $full   = (Get-CimInstance -Namespace root\wmi -ClassName BatteryFullChargedCapacity | Select-Object -First 1).FullChargedCapacity
    $design = (Get-CimInstance -Namespace root\wmi -ClassName BatteryStaticData | Select-Object -First 1).DesignedCapacity
    $cycles = (Get-CimInstance -Namespace root\wmi -ClassName BatteryCycleCount | Select-Object -First 1).CycleCount
    Emit 'battery_cycles' $cycles
    if ($full -and $design) {
        $h = [int]($full * 100 / $design)
        Emit 'battery_health_pct' $h
        if ($h -lt 80) { Warn 'battery' "battery health $h% of design capacity" }
    }
}

# BitLocker on the system drive (needs admin; skipped otherwise)
$bl = Get-BitLockerVolume -MountPoint $env:SystemDrive
if ($bl -and $bl.ProtectionStatus -ne 'On') { Warn 'security' "BitLocker is off on $env:SystemDrive" }

if ((Get-Setting 'BEACON_SLOW') -eq '1') {
    $searcher = (New-Object -ComObject Microsoft.Update.Session).CreateUpdateSearcher()
    $pending = $searcher.Search("IsInstalled=0 and IsHidden=0").Updates.Count
    Emit 'updates_pending' $pending
}

$body = ($out -join "`n") + "`n"

if ($DryRun) { Write-Output $body; exit 0 }

$url = Get-Setting 'BEACON_URL'
if (-not $url) { Write-Error 'beacon: BEACON_URL is not set (see the header of this script)'; exit 2 }
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
try {
    $null = Invoke-WebRequest -UseBasicParsing -Method Post -Uri "$url/api/checkin" -Body $body `
        -ContentType 'text/plain' -Headers @{ Authorization = "Bearer $(Get-Setting 'BEACON_TOKEN')" } -TimeoutSec 20
    exit 0
} catch {
    Write-Error "beacon: $($_.Exception.Message)"
    exit 1
}

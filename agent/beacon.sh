#!/usr/bin/env bash
# beacon.sh - report this machine's stats and warnings to the beacon hub.
#
# Prints plain key=value lines (one fact per line; disk=, gpu= and warn= may repeat)
# and POSTs them to the hub. The hub turns them into JSON, so nothing here needs jq.
#
# Written for old shells too: bash 2.x/3.x (macOS ships 3.2, Solaris 9 ships 2.05).
# No associative arrays, no +=, no printf -v, no mapfile, no [[ =~ ]].
#
# Usage:
#   beacon.sh            collect and send
#   beacon.sh -n         collect and print only (dry run)
#
# Config (environment, or the file in BEACON_CONF, default /etc/beacon.conf, then ~/.beacon.conf):
#   BEACON_URL=http://hub.example:8080     (http:// works without curl, via bash /dev/tcp)
#   BEACON_TOKEN=shared-secret
#   BEACON_NAME=override-hostname          (optional)
#   BEACON_SLOW=1                          (optional: also run slow checks like pending updates)
#   BEACON_INTERVAL_MIN=5                  (optional: how often this runs; the hub waits 3 intervals before 'offline')
#   BEACON_DISK_WARN_PCT=90                (optional: warn when a filesystem is at least this full)

BEACON_VERSION=1

PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/xpg4/bin:/usr/sfw/bin:/opt/csw/bin:$PATH
export PATH
LC_ALL=C
export LC_ALL

DRY_RUN=0
[ "$1" = "-n" ] && DRY_RUN=1

for f in "${BEACON_CONF:-/etc/beacon.conf}" "$HOME/.beacon.conf"; do
  if [ -r "$f" ]; then . "$f"; fi
done

OUT=""

# emit key value: one line; newlines and = in values become spaces
emit() {
  _k=$1; shift
  _v=`echo "$*" | tr '\n\r=' '   ' | sed 's/  */ /g; s/^ //; s/ $//'`
  OUT="$OUT$_k=$_v
"
}

# warn check message
warn() {
  emit warn "$1: $2"
}

have() {
  type "$1" >/dev/null 2>&1
}

# integer percent: pct used total
pct() {
  if [ -z "$2" ] || [ "$2" -eq 0 ] 2>/dev/null; then echo 0; return; fi
  echo $(( $1 * 100 / $2 ))
}

# ---------------------------------------------------------------- common

OS=`uname -s`
NAME=${BEACON_NAME:-`uname -n | sed 's/\..*//'`}
emit agent_version "$BEACON_VERSION"
[ -n "$BEACON_INTERVAL_MIN" ] && emit interval_min "$BEACON_INTERVAL_MIN"
emit host "$NAME"
emit os "$OS"
emit kernel "`uname -r`"
emit arch "`uname -m`"
emit bash "$BASH_VERSION"

# disks -> disk=mount|size_kb|used_kb|pct
# Columns are found from the use% field, so names with spaces (filesystem or mount) don't shift them.
# $1: space-separated mount globs to skip. On macOS read-only mounts (sealed system
# snapshot, disk images) are skipped too.
check_disks() {
  _skip=$1
  _seen=""
  _df="df -Pk"
  df -Pk / >/dev/null 2>&1 || _df="df -k"
  # GNU df (Linux): leave out in-memory and virtual filesystems by type, so real disks
  # mounted anywhere (microSD cards and USB drives under /run/media) are still checked
  [ "$OS" = "Linux" ] && df -Pk -x tmpfs / >/dev/null 2>&1 && \
    _df="df -Pk -x tmpfs -x devtmpfs -x squashfs -x overlay -x efivarfs -x ramfs -x fuse.portal -x fuse.gvfsd-fuse"
  _ro=""
  [ "$OS" = "Darwin" ] && _ro=`mount | awk '/read-only/ {sub(/ \(.*/, ""); sub(/^.* on /, ""); print}'`
  $_df 2>/dev/null | awk 'NR>1 {
      k=0; for (i=2; i<=NF; i++) if ($i ~ /^[0-9]+%$/) { k=i; break }
      if (k < 4 || $(k-3) == 0) next
      m=$(k+1); for (i=k+2; i<=NF; i++) m=m " " $i
      p=$k; sub("%","",p)
      dev = ($1 ~ /^\/dev\//) ? $1 : "-"
      print dev "|" m "|" $(k-3) "|" $(k-2) "|" p
    }' | while read _line; do
    _dev=`echo "$_line" | cut -d'|' -f1`
    _d=`echo "$_line" | cut -d'|' -f2-`
    _m=`echo "$_d" | cut -d'|' -f1`
    _hit=0
    set -f
    for _pat in $_skip; do
      case "$_m" in $_pat) _hit=1 ;; esac
    done
    set +f
    [ $_hit = 1 ] && continue
    if [ -n "$_ro" ] && echo "$_ro" | grep -x "$_m" >/dev/null; then continue; fi
    # same device mounted twice (btrfs subvolumes, bind mounts): report it once
    if [ "$_dev" != "-" ]; then
      case " $_seen " in *" $_dev "*) continue ;; esac
      _seen="$_seen $_dev"
    fi
    echo "disk=$_d"
    _p=`echo "$_d" | cut -d'|' -f4`
    if [ "$_p" -ge "${BEACON_DISK_WARN_PCT:-90}" ] 2>/dev/null; then
      _free=$(( `echo "$_d" | cut -d'|' -f2` - `echo "$_d" | cut -d'|' -f3` ))
      if [ $_free -ge 1048576 ]; then _free="$(( _free / 1048576 )) GB"; else _free="$(( _free / 1024 )) MB"; fi
      echo "warn=disk: $_m is ${_p}% full ($_free free)"
    fi
  done
}

check_nvidia() {
  have nvidia-smi || return 0
  _g=`nvidia-smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,driver_version --format=csv,noheader,nounits 2>&1`
  if [ $? -ne 0 ]; then
    warn nvidia "nvidia-smi failed: `echo "$_g" | head -1`"
    return 0
  fi
  echo "$_g" | while IFS=, read _i _n _u _mu _mt _t _dv; do
    _n=`echo $_n`; _t=`echo $_t`; _t=${_t%%.*}; _u=`echo $_u`; _u=${_u%%.*}
    echo "gpu=`echo $_i`|$_n|$_u|`echo $_mu`|`echo $_mt`|$_t"
    echo "gpu_driver=`echo $_dv`"
    if [ "$_t" -ge 85 ] 2>/dev/null; then echo "warn=gpu: GPU $_i ($_n) at ${_t}C"; fi
  done
}

# ---------------------------------------------------------------- SMART
# Each drive -> smart=id|model|ok/warn/FAILING|temp_c|power_on_hours|detail
# (temp_c -1 = unknown), plus a warn= line for anything not ok.

smart_udisks() {
  udisksctl dump 2>/dev/null | awk '
    function flush() {
      if (drive != "" && kind != "" && supported != "false" && updated + 0 > 0) {
        tc = (temp + 0 > 0) ? int(temp - 273.15 + 0.5) : -1
        st = "ok"; det = ""
        if (enabled == "false") { st = "warn"; det = det "SMART disabled; " }
        if (failing == "true") { st = "FAILING"; det = det "drive reports it is failing; " }
        if (bad + 0 > 0) { if (st == "ok") st = "warn"; det = det "bad sectors " bad "; " }
        if (attrfail + 0 > 0) { if (st == "ok") st = "warn"; det = det attrfail " attributes failing; " }
        if (crit != "") { st = "FAILING"; det = det "critical warning: " crit "; " }
        if (selftest != "" && selftest != "success" && selftest != "inprogress") { if (st == "ok") st = "warn"; det = det "self-test " selftest "; " }
        if (tc >= 65) { if (st == "ok") st = "warn"; det = det "running hot; " }
        sub(/; $/, "", det)
        print "smart=" drive "|" model "|" st "|" tc "|" hours "|" det
        if (st != "ok") print "warn=smart: " model ": " det
      }
      drive = ""; kind = ""; model = ""; temp = 0; hours = ""; failing = ""; bad = ""
      attrfail = ""; crit = ""; selftest = ""; supported = ""; enabled = ""; updated = 0
    }
    /^\/org\/freedesktop\/UDisks2\/drives\// { flush(); drive = $0; sub(/.*\//, "", drive); sub(/:$/, "", drive); next }
    /^\/org/ { flush(); next }
    drive == "" { next }
    /^    Model:/ { m = $0; sub(/^ *Model: */, "", m); model = m }
    /UDisks2\.Drive\.Ata:/ { kind = "ata" }
    /UDisks2\.NVMe\.Controller:/ { kind = "nvme" }
    $1 == "SmartSupported:" { supported = $2 }
    $1 == "SmartEnabled:" { enabled = $2 }
    $1 == "SmartFailing:" { failing = $2 }
    $1 == "SmartNumBadSectors:" { bad = $2 }
    $1 == "SmartNumAttributesFailing:" { attrfail = $2 }
    $1 == "SmartSelftestStatus:" { selftest = $2 }
    $1 == "SmartTemperature:" { temp = $2 }
    $1 == "SmartUpdated:" { updated = $2 }
    $1 == "SmartPowerOnSeconds:" { hours = int($2 / 3600) }
    $1 == "SmartPowerOnHours:" { hours = $2 }
    $1 == "SmartCriticalWarning:" { c = $0; sub(/^ *SmartCriticalWarning: */, "", c); gsub(/[^a-z_, ]/, "", c); crit = c }
    END { flush() }'
}

smart_smartctl() {
  for _dev in `smartctl --scan 2>/dev/null | awk '{print $1}'`; do
    _h=`smartctl -H $_dev 2>/dev/null | grep -i 'overall-health\|SMART Health Status'`
    _m=`smartctl -i $_dev 2>/dev/null | awk -F': *' '/Device Model|Model Number/ {print $2; exit}'`
    if echo "$_h" | grep -qi 'PASSED\|OK'; then
      echo "smart=$_dev|$_m|ok|-1||"
    else
      echo "smart=$_dev|$_m|FAILING|-1||${_h:-no health result}"
      echo "warn=smart: $_dev ($_m): ${_h:-no health result}"
    fi
  done
}

# ---------------------------------------------------------------- Linux

linux() {
  if [ -r /etc/os-release ]; then
    emit os_pretty "`. /etc/os-release; echo $PRETTY_NAME`"
  fi
  [ -r /sys/class/dmi/id/product_name ] && emit model "`cat /sys/class/dmi/id/sys_vendor 2>/dev/null` `cat /sys/class/dmi/id/product_name`"
  emit uptime_s "`cut -d. -f1 /proc/uptime`"

  _cpus=`grep -c '^processor' /proc/cpuinfo`
  emit cpus "$_cpus"
  emit cpu_model "`grep -m1 'model name' /proc/cpuinfo | cut -d: -f2`"
  set -- `cat /proc/loadavg`
  emit load1 "$1"; emit load5 "$2"; emit load15 "$3"
  _l=`echo "$1" | cut -d. -f1`
  if [ "$_l" -ge $(( _cpus * 2 )) ] 2>/dev/null; then warn load "load $1 on $_cpus CPUs"; fi

  # CPU busy % over one second
  set -- `grep '^cpu ' /proc/stat`; _t1=$(( $2+$3+$4+$5+$6+$7+$8 )); _i1=$(( $5+$6 ))
  sleep 1
  set -- `grep '^cpu ' /proc/stat`; _t2=$(( $2+$3+$4+$5+$6+$7+$8 )); _i2=$(( $5+$6 ))
  emit cpu_pct $(( 100 - ( (_i2 - _i1) * 100 / (_t2 - _t1 + 1) ) ))

  _mt=`awk '/^MemTotal:/ {print $2}' /proc/meminfo`
  _ma=`awk '/^MemAvailable:/ {print $2}' /proc/meminfo`
  [ -z "$_ma" ] && _ma=`awk '/^(MemFree|Cached|Buffers):/ {s+=$2} END {print s}' /proc/meminfo`
  emit mem_total_kb "$_mt"
  emit mem_used_kb $(( _mt - _ma ))
  _st=`awk '/^SwapTotal:/ {print $2}' /proc/meminfo`
  _sf=`awk '/^SwapFree:/ {print $2}' /proc/meminfo`
  emit swap_total_kb "$_st"; emit swap_used_kb $(( _st - _sf ))
  _mp=`pct $(( _mt - _ma )) $_mt`
  [ "$_mp" -ge 95 ] && warn memory "${_mp}% of RAM in use"

  # Image-based systems (Bazzite, Silverblue, CoreOS): / is a read-only image that always shows 100%
  _skip_extra=""
  [ -e /run/ostree-booted ] && _skip_extra="/ /usr /sysroot /sysroot/* /etc /var"
  OUT="$OUT`check_disks "/dev /dev/* /run /run/user/* /run/credentials/* /sys /sys/* /proc /boot/efi /var/lib/containers/* /snap/* /tmp/.mount_* $_skip_extra"`
"
  OUT="$OUT`check_nvidia`
"
  # NVIDIA card present but driver not working
  if have lspci && lspci 2>/dev/null | grep -i 'vga.*nvidia\|3d.*nvidia' >/dev/null; then
    have nvidia-smi || warn nvidia "NVIDIA GPU present but nvidia-smi not installed"
    [ -d /proc/driver/nvidia ] || warn nvidia "NVIDIA GPU present but the nvidia kernel module isn't loaded"
  fi

  if have systemctl; then
    _f=`systemctl --failed --no-legend --plain 2>/dev/null | awk '{print $1}' | tr '\n' ' '`
    [ -n "$_f" ] && warn systemd "failed units: $_f"
  fi
  [ -f /var/run/reboot-required ] && warn reboot "reboot required (/var/run/reboot-required)"
  if have needs-restarting; then
    needs-restarting -r >/dev/null 2>&1 || [ $? -ne 1 ] || warn reboot "reboot required (needs-restarting)"
  fi
  # newer kernel installed than running (Fedora/RHEL)
  if have rpm; then
    _newest=`rpm -q kernel-core kernel 2>/dev/null | grep -v 'not installed' | sed 's/^kernel-core-//; s/^kernel-//' | sort -V 2>/dev/null | tail -1`
    if [ -n "$_newest" ] && [ "$_newest" != "`uname -r`" ]; then
      warn reboot "running `uname -r`, newest installed $_newest"
    fi
  fi
  _taint=`cat /proc/sys/kernel/tainted 2>/dev/null`
  [ -n "$_taint" ] && [ "$_taint" != "0" ] && emit kernel_tainted "$_taint"

  # Admin web UI: Cockpit (port 9090) -> admin_url, linked from the dashboard
  if [ "`systemctl is-active cockpit.socket 2>/dev/null`" = "active" ] || \
     { have ss && ss -tln 2>/dev/null | grep ':9090 ' >/dev/null; }; then
    _ip=`ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p'`
    if [ -n "$_ip" ]; then
      emit admin_url "https://$_ip:9090"
      emit admin_name "Cockpit"
    fi
  fi

  # Laptop battery (sysfs): charge, cycles, health vs design capacity
  for _b in /sys/class/power_supply/BAT*; do
    [ -r "$_b/capacity" ] || continue
    emit battery_pct "`cat $_b/capacity`"
    _cyc=`cat $_b/cycle_count 2>/dev/null`
    [ -n "$_cyc" ] && [ "$_cyc" != "0" ] && emit battery_cycles "$_cyc"
    _full=`cat $_b/energy_full 2>/dev/null || cat $_b/charge_full 2>/dev/null`
    _des=`cat $_b/energy_full_design 2>/dev/null || cat $_b/charge_full_design 2>/dev/null`
    if [ -n "$_full" ] && [ -n "$_des" ] && [ "$_des" -gt 0 ] 2>/dev/null; then
      _h=$(( _full / (_des / 100) ))
      emit battery_health_pct "$_h"
      [ "$_h" -lt 80 ] && warn battery "battery health ${_h}% of design capacity"
    fi
    break
  done

  # SMART per drive. udisks2 polls SMART itself and lets normal users read it;
  # without udisks2, fall back to smartctl (root only).
  if have udisksctl; then
    OUT="$OUT`smart_udisks`
"
  elif have smartctl && [ "`id -u`" = "0" ]; then
    OUT="$OUT`smart_smartctl`
"
  fi

  # temperatures (coretemp/k10temp) via sysfs
  for _z in /sys/class/hwmon/hwmon*/temp1_input; do
    [ -r "$_z" ] || continue
    _n=`cat \`dirname $_z\`/name 2>/dev/null`
    case "$_n" in coretemp|k10temp|zenpower) ;; *) continue ;; esac
    _raw=`cat $_z 2>/dev/null`
    case "$_raw" in ''|*[!0-9]*) continue ;; esac
    _c=$(( _raw / 1000 ))
    emit cpu_temp_c "$_c"
    [ "$_c" -ge 90 ] && warn temp "CPU at ${_c}C"
    break
  done

  if [ "$BEACON_SLOW" = "1" ]; then
    _u=""
    if have dnf; then
      _u=`dnf -q check-update 2>/dev/null | grep -c '^[a-zA-Z0-9]'`
    elif have apt-get; then
      _u=`apt-get -s upgrade 2>/dev/null | grep -c '^Inst '`
    fi
    if [ -n "$_u" ]; then
      emit updates_pending "$_u"
      [ "$_u" -gt 0 ] && warn updates "$_u package update(s) pending"
    fi
    if have flatpak; then
      _fu=`flatpak remote-ls --updates --columns=application 2>/dev/null | grep -c .`
      emit flatpak_updates_pending "$_fu"
      [ "$_fu" -gt 0 ] && warn updates "$_fu Flatpak update(s) pending"
    fi
  fi
}

# ---------------------------------------------------------------- macOS

darwin() {
  emit os_pretty "macOS `sw_vers -productVersion`"
  emit model "`sysctl -n hw.model`"
  emit cpu_model "`sysctl -n machdep.cpu.brand_string`"
  _boot=`sysctl -n kern.boottime | sed 's/^{ sec = \([0-9]*\),.*/\1/'`
  emit uptime_s $(( `date +%s` - _boot ))
  _cpus=`sysctl -n hw.ncpu`
  emit cpus "$_cpus"
  set -- `sysctl -n vm.loadavg | tr -d '{}'`
  emit load1 "$1"; emit load5 "$2"; emit load15 "$3"

  _idle=`top -l 2 -n 0 -s 1 | awk '/CPU usage/ {v=$7} END {sub("%","",v); print int(v)}'`
  emit cpu_pct $(( 100 - _idle ))

  _mt=$(( `sysctl -n hw.memsize` / 1024 ))
  _ps=`sysctl -n hw.pagesize`
  _avail=`vm_stat | awk -v ps=$_ps '/Pages free|Pages inactive|Pages speculative|Pages purgeable/ {gsub("\\\\.","",$NF); s+=$NF} END {print int(s*ps/1024)}'`
  emit mem_total_kb "$_mt"
  emit mem_used_kb $(( _mt - _avail ))
  _sw=`sysctl -n vm.swapusage`
  emit swap_used_kb "`echo $_sw | awk '{u=$6; sub("M","",u); print int(u*1024)}'`"
  _pressure=`sysctl -n kern.memorystatus_vm_pressure_level 2>/dev/null`
  [ "$_pressure" -ge 4 ] 2>/dev/null && warn memory "macOS memory pressure is critical"
  [ "$_pressure" = "2" ] && warn memory "macOS memory pressure is elevated"

  OUT="$OUT`check_disks '/dev /System/Volumes/VM /System/Volumes/Preboot /System/Volumes/Update /System/Volumes/xarts /System/Volumes/iSCPreboot /System/Volumes/Hardware /Volumes/Recovery /Library/Developer/* /private/var/folders/*'`
"
  # battery health from the IOKit registry (fast; no system_profiler)
  _b=`ioreg -r -c AppleSmartBattery 2>/dev/null`
  if [ -n "$_b" ]; then
    _cyc=`echo "$_b" | awk -F'= ' '/"CycleCount" =/ {print $2; exit}'`
    # Keys can be top-level ("Key" = 1) or nested in BatteryData ("Key"=1), depending on the macOS version
    _max=`echo "$_b" | grep -oE '"(AppleRawMaxCapacity|NominalChargeCapacity)" ?= ?[0-9]+' | head -1 | grep -oE '[0-9]+$'`
    _des=`echo "$_b" | grep -oE '"DesignCapacity" ?= ?[0-9]+' | head -1 | grep -oE '[0-9]+$'`
    _chg=`pmset -g batt | grep -o '[0-9]*%' | head -1 | tr -d %`
    emit battery_cycles "$_cyc"
    emit battery_pct "$_chg"
    if [ -n "$_max" ] && [ -n "$_des" ]; then
      _h=`pct $_max $_des`
      emit battery_health_pct "$_h"
      [ "$_h" -lt 80 ] && warn battery "battery health ${_h}% of design capacity"
    fi
  fi
  # SMART status of physical disks (diskutil; no root needed)
  for _d in `diskutil list physical 2>/dev/null | awk '/^\/dev\/disk/ {print $1}'`; do
    _i=`diskutil info $_d 2>/dev/null`
    _st=`echo "$_i" | awk -F': *' '/SMART Status/ {print $2; exit}'`
    _m=`echo "$_i" | awk -F': *' '/Device \/ Media Name/ {print $2; exit}'`
    case "$_st" in
      Verified) emit smart "`basename $_d`|$_m|ok|-1||" ;;
      ''|'Not Supported') ;;
      *) emit smart "`basename $_d`|$_m|FAILING|-1||SMART status: $_st"; warn smart "$_m: SMART status $_st" ;;
    esac
  done
  fdesetup status 2>/dev/null | grep -q 'On' || warn security "FileVault is off"
  [ "`spctl --status 2>/dev/null`" = "assessments enabled" ] || warn security "Gatekeeper is disabled"
  if [ "$BEACON_SLOW" = "1" ]; then
    _u=`softwareupdate -l 2>/dev/null | grep -c '^\* Label'`
    emit updates_pending "$_u"
  fi
  # GPU: Apple silicon has no nvidia-smi; report the chip
  emit gpu_model "`system_profiler SPDisplaysDataType 2>/dev/null | awk -F': ' '/Chipset Model/ {print $2; exit}'`"
}

# ---------------------------------------------------------------- Solaris (vintage)

sunos() {
  emit os_pretty "`head -1 /etc/release | sed 's/^ *//'`"
  emit model "`uname -i`"
  _cpus=`psrinfo 2>/dev/null | wc -l | tr -d ' '`
  emit cpus "$_cpus"
  emit cpu_model "`psrinfo -v 2>/dev/null | awk '/operates at/ {print $2, $(NF-1), $NF; exit}'`"
  set -- `uptime | sed 's/.*load average: //; s/,//g'`
  emit load1 "$1"; emit load5 "$2"; emit load15 "$3"
  # vmstat: second sample is the current one; columns: free (KB) ... id (last)
  _vm=`vmstat 1 2 | tail -1`
  emit cpu_pct $(( 100 - `echo $_vm | awk '{print $NF}'` ))
  _mt=$(( `prtconf 2>/dev/null | awk '/Memory size/ {print $3}'` * 1024 ))
  _free=`echo $_vm | awk '{print $5}'`
  emit mem_total_kb "$_mt"
  emit mem_used_kb $(( _mt - _free ))
  OUT="$OUT`check_disks '/proc /dev/fd /etc/mnttab /var/run /system/* /platform/* /lib/libc.so.1 /etc/svc/volatile'`
"
  # Solaris 10: services in maintenance and FMA faults
  if have svcs; then
    _x=`svcs -x 2>/dev/null | awk '/^svc:/ {print $1}' | tr '\n' ' '`
    [ -n "$_x" ] && warn smf "services not running: $_x"
  fi
  if have fmadm && [ "`/usr/xpg4/bin/id -u 2>/dev/null`" = "0" ]; then
    _f=`fmadm faulty 2>/dev/null | grep -c 'faulty\|degraded'`
    [ "$_f" -gt 0 ] && warn fma "$_f FMA fault(s); run fmadm faulty"
  fi
  # disk errors since boot
  iostat -En 2>/dev/null | awk '/Errors:/ {h=$4+$7+$10; if (h>0) print $1 " soft/hard/transport errors " $4 "/" $7 "/" $10}' | while read _e; do
    echo "warn=disk: $_e"
  done
}

# ---------------------------------------------------------------- IRIX (vintage, untested)

irix() {
  emit os_pretty "IRIX `uname -R 2>/dev/null || uname -r`"
  emit model "`hinv -c processor 2>/dev/null | head -1`"
  set -- `uptime | sed 's/.*load average: //; s/,//g'`
  emit load1 "$1"; emit load5 "$2"; emit load15 "$3"
  emit mem_total_kb $(( `hinv 2>/dev/null | awk '/Main memory size/ {print $4}'` * 1024 ))
  OUT="$OUT`check_disks '/proc /hw /dev/fd'`
"
}

case "$OS" in
  Linux)   linux ;;
  Darwin)  darwin ;;
  SunOS)   sunos ;;
  IRIX*)   irix ;;
  *)       warn agent "no collector for $OS yet" ;;
esac

# drop blank lines
OUT=`echo "$OUT" | grep -v '^$' | grep -v '^[a-z_]*=$'`

# ---------------------------------------------------------------- send

if [ $DRY_RUN = 1 ]; then
  echo "$OUT"
  exit 0
fi

if [ -z "$BEACON_URL" ]; then
  echo "beacon: BEACON_URL is not set (see $0 header)" >&2
  exit 2
fi

if have curl; then
  echo "$OUT" | curl -fsS -m 20 -X POST \
    -H "Content-Type: text/plain" -H "Authorization: Bearer $BEACON_TOKEN" \
    --data-binary @- "$BEACON_URL/api/checkin"
  exit $?
fi

# No curl (vintage boxes): plain HTTP through bash's /dev/tcp
case "$BEACON_URL" in
  http://*) ;;
  *) echo "beacon: no curl, and /dev/tcp only does http:// URLs" >&2; exit 2 ;;
esac
_hp=`echo "$BEACON_URL" | sed 's#^http://##; s#/.*##'`
_h=`echo "$_hp" | cut -d: -f1`
_p=`echo "$_hp" | cut -s -d: -f2`
_p=${_p:-80}
_body="$OUT
"
_len=`printf '%s' "$_body" | wc -c | tr -d ' '`
exec 3<>/dev/tcp/$_h/$_p || exit 3
printf 'POST /api/checkin HTTP/1.0\r\nHost: %s\r\nContent-Type: text/plain\r\nAuthorization: Bearer %s\r\nContent-Length: %s\r\n\r\n%s' \
  "$_hp" "$BEACON_TOKEN" "$_len" "$_body" >&3
_status=`head -1 <&3`
exec 3>&-
case "$_status" in
  *" 2"[0-9][0-9]*) exit 0 ;;
  *) echo "beacon: hub said: $_status" >&2; exit 1 ;;
esac

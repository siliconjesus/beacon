# beacon

A small check-in dashboard for every machine in the house, from current Macs and
Fedora boxes to 1990s Sun workstations.

Each machine runs a tiny agent every few minutes. It reports CPU, memory, GPU and
disk use plus warnings specific to that OS and hardware. A hub stores the
reports and shows them on a web page. A machine that stops checking in shows up as **offline**.

```
 beacon.sh  (Linux, macOS, Solaris, IRIX)  ─┐  key=value lines
 beacon.ps1 (Windows)                       ─┼─ POST /api/checkin ──▶ beacon-hub (Go + SQLite) ──▶ web dashboard
 old boxes without curl: bash /dev/tcp      ─┘                                                └▶ /api/hosts (JSON)
```

## Agents

### `agent/beacon.sh`

Plain bash, written for old shells too: bash 2.05 (Solaris 9) and 3.2 (macOS).
It doesn't use `jq` or any other extra tool. It sends with `curl` when it's installed,
and otherwise opens the connection with bash's own `/dev/tcp` (plain HTTP).

```bash
agent/beacon.sh -n
```

Prints what it would send, without sending.

| OS | Stats | Warnings |
|---|---|---|
| Linux | CPU %, load, memory, swap, disks, NVIDIA GPUs (`nvidia-smi`), CPU temperature, laptop battery (charge, cycles, health), SMART per drive (health, temperature, power-on hours; read from udisks2 without root, or `smartctl` as root), uptime | SMART failing, bad sectors, NVMe critical warnings, failed self-tests or drive ≥ 65 °C, battery health < 80%, disk ≥ 90% (adjustable, with GB free; removable disks such as microSD cards included), memory ≥ 95%, load > 2× CPUs, failed systemd units, reboot needed (newer kernel installed, `needs-restarting`), NVIDIA card present but driver not loaded, GPU ≥ 85 °C, CPU ≥ 90 °C, SMART health (as root), pending updates (`BEACON_SLOW=1`) |
| macOS | CPU %, load, memory, swap, data volume, battery cycles and health, GPU model, SMART status per disk (`diskutil`) | SMART not verified, disk ≥ 90%, memory pressure, battery health < 80%, FileVault off, Gatekeeper off, pending updates (`BEACON_SLOW=1`) |
| Solaris | CPU %, load, memory, disks | disk ≥ 90%, SMF services not running (10+), FMA faults (10+, root), disk errors from `iostat -En` |
| IRIX | load, memory, disks | disk ≥ 90% (untested) |

### `agent/beacon.ps1`

Same wire format, for Windows PowerShell 5.1 (built into Windows 10/11) and PowerShell 7.
It reports CPU, memory, page file, fixed disks, NVIDIA GPUs, and battery health on laptops.
It warns about:
- disks 90% or more full
- physical disk health
- GPU device errors
- reboot pending
- Defender off or out of date
- automatic services that are stopped
- critical System events in the last 24 hours (e.g. unexpected shutdowns)
- BitLocker off (when run as admin)
- pending updates (`BEACON_SLOW=1`)

It hasn't been run on Windows yet.

### Config

Settings come from environment variables or a config file: `/etc/beacon.conf`,
`~/.beacon.conf`, or `C:\ProgramData\beacon\beacon.conf`. See `deploy/beacon.conf.example`.
Keep the file mode 600, since it holds the token.

### Installing by hand (no Ansible, no sshd): Steam Deck and similar

`agent/install-user.sh` installs the agent for the current user only: no root, nothing
outside your home folder (so SteamOS updates leave it alone), and no SSH server needed.
On a Steam Deck, open this page in Desktop Mode's browser and copy the command into Konsole:

```bash
curl -fsSL https://raw.githubusercontent.com/siliconjesus/beacon/main/agent/install-user.sh | bash -s -- --url http://HUB:8080 --token-from-ssh USER@HUB:.config/beacon-hub.env --interval 360 --slow
```

- `--token-from-ssh` logs in to the hub machine as an SSH *client* (it asks for that
  machine's password) and copies the token; or pass `--token TOKEN` directly.
- `--interval 360` checks in every 6 hours of awake time; the dashboard waits 18 hours before
  showing the Deck offline. `--slow` adds update checks. `--name NAME` sets the dashboard name.
- Run the same command again to update the agent.
- Steam Deck tips: **Steam + X** opens the on-screen keyboard; **Ctrl+Shift+V** pastes in Konsole.

### Running on a schedule (every 5 minutes)

| OS | File |
|---|---|
| Linux (systemd) | `deploy/timers/beacon.service` + `beacon.timer` |
| macOS | `deploy/timers/com.siliconjesus.beacon.plist` (launchd) |
| Solaris, IRIX, other cron | `deploy/timers/crontab.txt` |
| Windows | `deploy/timers/install-windows-task.ps1` (Task Scheduler, runs as SYSTEM) |

### Installing with Ansible

`ansible/roles/beacon_agent` installs the agent, its config (mode 600) and the timer on
Linux (systemd), macOS (launchd) and Windows (Task Scheduler; untested). Solaris and IRIX
stay manual (cron).

| Variable | Default | |
|---|---|---|
| `beacon_agent_url` | (required) | Hub address |
| `beacon_agent_token` | (required) | Keep it in a vault or read it from a 600-mode file |
| `beacon_agent_scope` | `system` | `system`: root install, root-only checks work (needs become). `user`: home-directory install, no sudo (Linux needs `loginctl enable-linger`) |
| `beacon_agent_name` | hostname | Name on the dashboard |
| `beacon_agent_slow` | `false` | Also count pending updates |
| `beacon_agent_interval_minutes` | `5` | The hub waits three intervals before showing the host offline |
| `beacon_agent_disk_warn_pct` | `90` | Warn when any filesystem is at least this full |

See `ansible/example-playbook.yml`. The role passes `ansible-lint` (production profile),
and a second run changes nothing.

## Hub

Written in Go, using only the standard library plus pure-Go SQLite, so it doesn't need cgo.
The web page is server-rendered HTML that htmx refreshes every 30 seconds.
htmx is bundled into the binary, so the page works without internet access.

```bash
cd hub && go build -o beacon-hub .
```

```bash
BEACON_TOKEN=$(openssl rand -hex 16) ./beacon-hub -listen :8080 -db beacon.db
```

Flags:
- `-stale 15m`: how long without a check-in before a machine shows as offline.
- `-keep 336h`: how much history to keep (14 days).
- `-forget <host>`: remove a machine and its history.
- `-unifi-interval 30m`: how often to poll the UniFi console, when UniFi statistics are on.

| Path | What |
|---|---|
| `/` | All machines: offline first, then ones with warnings. Machines running Cockpit get a **Cockpit ↗** button |
| `/network` | **UniFi statistics** tab (optional, see below): clients, UniFi devices, networks, Wi-Fi, firewall zones and policies, port forwards, static DNS; every table filters and sorts |
| `/host/<name>` | One machine: warnings, disks, GPUs, SMART per drive, 24-hour graphs, every reported value |
| `POST /api/checkin` | Agent check-in (`Authorization: Bearer <token>`) |
| `GET /api/hosts`, `/api/hosts/<name>` | JSON for scripts |
| `/healthz` | Health check |

### UniFi statistics (optional)

The hub can also show what a UniFi console (UDM, UDM Pro, Cloud Key) knows about the network,
on a second tab next to **Reporting systems**. Set two environment variables, in the same
file as `BEACON_TOKEN`:

```bash
UNIFI_URL=https://192.0.2.1          # the console
UNIFI_API_KEY=...                    # UniFi Network → Settings → Control Plane → Integrations
# UNIFI_SITE=default                 # if you renamed the site
# UNIFI_VERIFY_TLS=1                 # if the console has a trusted certificate
```

- The hub polls every 30 minutes (`-unifi-interval`); **Refresh now** on the tab polls at once (at most once a minute).
  The snapshot is kept in memory only, and a restart polls straight away.
- Only GET requests are sent. Only the fields shown on the page are kept: Wi-Fi passphrases,
  RADIUS secrets and other credentials in the API responses are dropped.
- "Connected" means connected when the hub last polled, not live.
- The tab lists every client's name, IP and MAC. The dashboard has no login, so keep it on the LAN.
- Times are shown in the hub's time zone. The Quadlet files pass the host's zone in (`Timezone=local`); elsewhere set `TZ`.

The dashboard itself has no login. Keep it on the LAN, or put it behind an OpenShift
route with OAuth proxy if it ever leaves the house.

### Deploying

- **Container:** `podman build -t beacon-hub -f Containerfile .` (UBI 9 micro base, runs as non-root).
- **Podman on a Fedora/RHEL host:** `deploy/podman/beacon-hub.rootless.container` runs it as a user service with no root except two one-time steps (linger and a firewall port); `deploy/podman/beacon-hub.container` is the system-wide version.
- **OpenShift:** `deploy/openshift/beacon.yaml` (PVC, Deployment with one replica, Service, Route).
  SQLite allows only one writer, so keep `replicas: 1` and the `Recreate` strategy.

Vintage machines can only send plain HTTP, and they live on an isolated network. Point
them at a hub (or a relay) on the Linux host that the vintage network can reach.

## Tests

```bash
cd hub && go test ./...
```

Tested on 2026-12-01:
- hub on macOS
- agent on macOS bash 3.2, both with curl and with `/dev/tcp`
- agent on a Fedora container (the Linux branch)
- container build and rootless podman Quadlet on Fedora 45, with the agent as a systemd user timer
- wrong token rejected

Not yet tested:
- Solaris, IRIX and Windows agents
- the OpenShift deployment

## License

MIT (see `LICENSE`). Bundles [htmx](https://htmx.org) 2.0.4 (`hub/web/static/htmx.min.js`), which is under the BSD Zero-Clause license.

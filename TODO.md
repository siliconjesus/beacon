# beacon task list

Status keys: `[ ]` to do, `[~]` in progress, `[x]` done, `[-]` dropped.

## Done
- [x] bash agent (Linux, macOS, Solaris, IRIX), PowerShell agent (Windows)
- [x] Go hub: check-in API, SQLite, dashboard + per-host page (htmx), JSON API
- [x] Tested on macOS (curl and /dev/tcp paths), Fedora container (Linux branch), hub on macOS

## Next
- [x] Published as a public repo: github.com/siliconjesus/beacon (MIT)
- [x] Hub running on an always-on Fedora 45 host as a rootless podman Quadlet (2026-12-01); OpenShift later
- [x] Container image builds (36.5 MB) and runs under rootless Quadlet
- [ ] Test the OpenShift deploy
- [x] Ansible role `beacon_agent` (Linux, macOS; Windows untested); used on a Fedora host and a Mac, idempotent
- [ ] Use the role from ansible-workstation for the Fedora AI/gaming box
- [ ] Test the PowerShell agent on a Windows machine
- [ ] Test on a vintage Sun once one boots (bash 2.05, /dev/tcp path, prstat/vmstat parsing)
- [ ] Vintage network: relay or hub address the vintage VLAN can reach
- [ ] Dashboard login (OpenShift OAuth proxy, or basic auth) if it ever leaves the LAN
- [ ] Alerts: notify when a host goes offline or gets a new warning (ntfy, email, or Mastodon DM)
- [ ] Optional `/metrics` endpoint for Prometheus/Grafana graphs
- [ ] Hardware facts in the agent for inventory.md (serials, RAM slots) so discovery and beacon share data

## Log
- 2026-12-01: Created. Agents, hub, deploy files; tested on macOS and a Fedora container.
- 2026-12-01: Published to GitHub (public, MIT).
- 2026-12-01: First real deployment: rootless Quadlet hub on Fedora 45; agents on that host (systemd user timer) and a Mac (launchd).
- 2026-12-01: Added the beacon_agent Ansible role; replaced the hand-made agent installs with it.
- 2026-12-01: Fixes from the first Bazzite host: decimal GPU temps (NVIDIA 620), skip the read-only / on ostree systems, sensors that return no data.
- 2026-12-01: Linux laptop battery (charge, cycles, health) from sysfs.
- 2026-12-01: macOS battery health on macOS 27 (capacity keys moved into BatteryData).
- 2026-12-01: SMART per drive: udisks2 on Linux (no root), smartctl fallback as root, diskutil on macOS; hub shows a Drives table.
- 2026-12-01: Per-host offline window from the agent's interval; Flatpak/package update warnings (slow checks); disk check includes removable disks, dedupes btrfs subvolumes, adjustable threshold, GB free in warnings.
- 2026-12-01: agent/install-user.sh: one-command per-user install (no root, no sshd) for the Steam Deck and similar.
- 2026-12-01: Skip AppImage self-mounts (/tmp/.mount_*), which always read 100%.
- 2026-12-01: Cockpit detection (admin_url); dashboard shows a link on the card and host page; hub only accepts http(s) admin links.

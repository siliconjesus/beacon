# beacon task list

Status keys: `[ ]` to do, `[~]` in progress, `[!]` blocked, `[?]` idea (not committed to), `[x]` done, `[-]` dropped.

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
- [ ] **DNS check per host** (2026-12-14): each host page lists the DNS names that should point at it (its own name plus service aliases, e.g. the hub, identity server, job queue, dashboards) and checks them: forward record resolves to the host's address, reverse record matches, CNAMEs land on the right host. Expected names come from the agent's config (or a hub-side list); mismatches show as warnings like the OS/hardware ones
- [ ] **Web interfaces as links** (2026-12-14): show every web UI a host runs as a link on its card and host page, not just Cockpit. Agent reports a list (`web_urls`, name + URL), from detection of known services (Cockpit, Proxmox, IdM, Keycloak, AAP, Grafana, the hub itself, an artifact server) plus extra entries from the agent's config file for anything it can't detect; hub keeps accepting http(s) links only
- [ ] Hardware facts in the agent for inventory.md (serials, RAM slots) so discovery and beacon share data
- [x] **UniFi statistics tab** (2026-12-05): optional collector polls the console's read-only API every 30 minutes; clients (with who's connected), devices, networks, Wi-Fi, zones, firewall policies, port forwards, static DNS
- [!] Deploy the UniFi tab on the running hub: code deployed 2026-12-05; blocked on a dedicated UniFi API key (password manager lockout, see projects/TODO.md → Pinned)
- [ ] **Network security alerts:** a hub-side collector that polls the UniFi gateway's IPS/threat events and alarms (read-only API key) and stores them in SQLite
  - [ ] Dashboard: an alerts section on the UniFi statistics tab (newest first, filter internal vs external source, by signature and target), and per-host alerts on the host page when the destination is a known host
  - [ ] Dedupe repeat events into counts; mark alerts as reviewed; keep a retention window
  - [ ] Generic source interface so other feeds (firewall logs, sshd failures from agents) can plug in later
  - [ ] Feed into the Alerts task above (notify on new external alerts)
  - [ ] No real IPs or network details in the repo: config and test fixtures only, scrubbed
- [ ] **Rename beacon** (may be replaced by forking the whole-house dashboard out of beacon; idea tracked privately): it's growing from a check-in dashboard into a monitoring hub (hosts plus network security). Pick a name, then rename the GitHub repo, Go module path, binaries (`beacon-hub`), agent files, container image, Quadlet/OpenShift manifests, Ansible role `beacon_agent`, the hub's DNS names (keep the old ones as aliases during the move), and the trackers that mention it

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
- 2026-12-05: Added UniFi security alert monitoring and the rename task.
- 2026-12-05: UniFi statistics tab (Reporting systems / UniFi statistics tabs in the header); hub times follow the host time zone in the Quadlet files.

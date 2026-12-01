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
- [ ] Ansible role to install the agent + config + timer: Fedora box (ansible-workstation), other Linux/Macs (ubnt-ansible discovery inventory)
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

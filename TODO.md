# beacon task list

Status keys: `[ ]` to do, `[~]` in progress, `[x]` done, `[-]` dropped.

## Done
- [x] bash agent (Linux, macOS, Solaris, IRIX), PowerShell agent (Windows)
- [x] Go hub: check-in API, SQLite, dashboard + per-host page (htmx), JSON API
- [x] Tested on macOS (curl and /dev/tcp paths), Fedora container (Linux branch), hub on macOS

## Next
- [x] Published as a public repo: github.com/siliconjesus/beacon (MIT)
- [ ] Pick the hub's home: an always-on Linux host (podman Quadlet) now, OpenShift once the cluster is up
- [ ] Build and test the container image (`podman build`), then the Quadlet and OpenShift deploys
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

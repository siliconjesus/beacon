#!/usr/bin/env bash
# install-user.sh - install the beacon agent for the current user (no root, no sshd).
# Downloads beacon.sh, writes ~/.beacon.conf (mode 600) and a systemd user timer.
# For machines you can't (or don't want to) reach with Ansible, such as a Steam Deck.
#
#   curl -fsSL https://raw.githubusercontent.com/siliconjesus/beacon/main/agent/install-user.sh | bash -s -- \
#     --url http://hub:8080 --token-from-ssh user@hub:.config/beacon-hub.env [options]
#
# Options:
#   --url URL                 hub address (required)
#   --token TOKEN             the shared token, or:
#   --token-from-ssh SRC      copy the BEACON_TOKEN line from a file on another machine over ssh
#                             (this machine is only the ssh client), e.g. user@hub:.config/beacon-hub.env
#   --interval MINUTES        how often to check in (default 5)
#   --slow                    also check for pending updates (package manager, Flatpak, SteamOS)
#   --disk-warn PCT           warn when a filesystem is at least this full (default 90)
#   --name NAME               name on the dashboard (default: hostname)
#   --no-enable               install files only; don't start the timer (for testing)
set -e

RAW=https://raw.githubusercontent.com/siliconjesus/beacon/main/agent/beacon.sh
URL="" TOKEN="" TOKEN_SSH="" INTERVAL=5 SLOW=0 DISK=90 NAME="" ENABLE=1
while [ $# -gt 0 ]; do
  case "$1" in
    --url) URL=$2; shift ;;
    --token) TOKEN=$2; shift ;;
    --token-from-ssh) TOKEN_SSH=$2; shift ;;
    --interval) INTERVAL=$2; shift ;;
    --slow) SLOW=1 ;;
    --disk-warn) DISK=$2; shift ;;
    --name) NAME=$2; shift ;;
    --no-enable) ENABLE=0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
  shift
done
[ -n "$URL" ] || { echo "--url is required" >&2; exit 2; }

if [ -z "$TOKEN" ] && [ -n "$TOKEN_SSH" ]; then
  echo "Fetching the token from ${TOKEN_SSH%%:*} (you may be asked for its password)..."
  TOKEN=$(ssh "${TOKEN_SSH%%:*}" "grep '^BEACON_TOKEN=' '${TOKEN_SSH#*:}'" </dev/null | head -1 | cut -d= -f2-)
fi
[ -n "$TOKEN" ] || { echo "no token: use --token or --token-from-ssh" >&2; exit 2; }

mkdir -p "$HOME/.local/bin" "$HOME/.config/systemd/user"
curl -fsSL "$RAW" -o "$HOME/.local/bin/beacon.sh.new"
mv "$HOME/.local/bin/beacon.sh.new" "$HOME/.local/bin/beacon.sh"
chmod 755 "$HOME/.local/bin/beacon.sh"

umask 077
{
  echo "BEACON_URL=$URL"
  echo "BEACON_TOKEN=$TOKEN"
  echo "BEACON_INTERVAL_MIN=$INTERVAL"
  echo "BEACON_DISK_WARN_PCT=$DISK"
  [ "$SLOW" = 1 ] && echo "BEACON_SLOW=1"
  [ -n "$NAME" ] && echo "BEACON_NAME=$NAME"
} > "$HOME/.beacon.conf"
umask 022

cat > "$HOME/.config/systemd/user/beacon.service" <<EOF
[Unit]
Description=beacon check-in

[Service]
Type=oneshot
Environment=BEACON_CONF=%h/.beacon.conf
ExecStart=%h/.local/bin/beacon.sh
Nice=19
EOF
cat > "$HOME/.config/systemd/user/beacon.timer" <<EOF
[Unit]
Description=beacon check-in every $INTERVAL minutes

[Timer]
OnBootSec=5min
OnUnitActiveSec=${INTERVAL}min
RandomizedDelaySec=30s

[Install]
WantedBy=timers.target
EOF

echo "Installed: ~/.local/bin/beacon.sh, ~/.beacon.conf (600), systemd user timer every $INTERVAL min"
if [ "$ENABLE" = 1 ]; then
  systemctl --user daemon-reload
  systemctl --user enable --now beacon.timer
  if systemctl --user start beacon.service; then
    echo "First check-in sent. Open $URL to see this machine."
  else
    echo "First check-in failed; see: journalctl --user -u beacon.service -n 20" >&2
    exit 1
  fi
fi

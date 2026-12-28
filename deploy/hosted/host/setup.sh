#!/bin/bash
# Prepare a new Ubuntu 24.04 server for hosted Portr. Safe to run again.
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
	echo "run this as root" >&2
	exit 1
fi
if ! grep -qsE '^(ssh|ecdsa|sk)-' /root/.ssh/authorized_keys; then
	echo "add an SSH key for root first: this script turns off password logins" >&2
	exit 1
fi

here="$(cd "$(dirname "$0")" && pwd)"

export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -qy docker.io docker-buildx docker-compose-v2 ufw unattended-upgrades

# The provider's firewall limits who can reach port 22. Leaving it open here
# means a changed home address can't lock you out for good.
ufw default deny incoming
ufw default allow outgoing
ufw limit 22/tcp
ufw allow 80/tcp
ufw allow 443/tcp
ufw allow 30001:40001/tcp
ufw --force enable

install -Dm644 "$here/sshd.conf" /etc/ssh/sshd_config.d/00-portr.conf
install -Dm644 "$here/journald.conf" /etc/systemd/journald.conf.d/portr.conf
install -Dm644 "$here/sysctl.conf" /etc/sysctl.d/60-portr.conf
install -Dm644 "$here/apt.conf" /etc/apt/apt.conf.d/20auto-upgrades
install -Dm644 "$here/portr-backup.service" /etc/systemd/system/portr-backup.service
install -Dm644 "$here/portr-backup.timer" /etc/systemd/system/portr-backup.timer
sshd -t
sysctl --quiet --system

systemctl daemon-reload
systemctl reload-or-restart ssh
systemctl restart systemd-journald
systemctl enable --now docker portr-backup.timer
echo "ready"

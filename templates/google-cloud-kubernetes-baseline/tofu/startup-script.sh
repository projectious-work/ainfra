#!/bin/sh
# Google runs this script as root at every boot. The Debian images of Google
# take their users and SSH keys from the metadata server, not from cloud-init.
set -eu

cat >/etc/ssh/sshd_config.d/99-ainfra-hardening.conf <<'CONF'
PermitRootLogin no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
CONF
chmod 0644 /etc/ssh/sshd_config.d/99-ainfra-hardening.conf

# This script can run before the SSH service, which creates the directory that
# the check needs. A problem with SSH must not prevent the package installation.
failed=0
mkdir -p /run/sshd
if ! sshd -t || ! systemctl try-reload-or-restart ssh; then
  echo "ainfra: the SSH hardening is not active" >&2
  failed=1
fi

# Later upgrades are the task of unattended-upgrades, which Ansible sets up.
marker=/var/lib/ainfra-first-boot
if [ ! -e "$marker" ]; then
  export DEBIAN_FRONTEND=noninteractive
  # The package timers of Debian can hold the lock of the lists at first boot.
  tries=0
  until apt-get update; do
    tries=$((tries + 1))
    [ "$tries" -lt 30 ] || exit 1
    sleep 10
  done
  set -- -y -o DPkg::Lock::Timeout=600 \
    -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold
  apt-get "$@" upgrade
  apt-get "$@" install ca-certificates python3 sudo
  touch "$marker"
fi
exit "$failed"

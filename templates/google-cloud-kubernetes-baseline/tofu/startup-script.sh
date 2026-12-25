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
sshd -t
systemctl try-reload-or-restart ssh

# Later upgrades are the task of unattended-upgrades, which Ansible sets up.
marker=/var/lib/ainfra-first-boot
if [ ! -e "$marker" ]; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update
  apt-get -y upgrade
  apt-get -y install ca-certificates python3 sudo
  touch "$marker"
fi

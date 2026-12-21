#!/bin/sh
# The worker's entrypoint (packaging/worker/Dockerfile): AUTHORIZED_KEY becomes cf's authorized_keys, a host key is
# made the first time (in /etc/ssh/host-keys, which make worker-dev keeps on a volume so ssh doesn't see a new host
# after a rebuild), and sshd runs in the foreground, logging to stderr.
set -eu
if [ -z "${AUTHORIZED_KEY:-}" ]; then
	echo "worker: AUTHORIZED_KEY isn't set (the public key to let in)" >&2
	exit 1
fi
mkdir -p /etc/ssh/host-keys /run/sshd
chmod 700 /etc/ssh/host-keys
[ -f /etc/ssh/host-keys/ssh_host_ed25519_key ] || ssh-keygen -q -t ed25519 -N '' -f /etc/ssh/host-keys/ssh_host_ed25519_key
chown cf:cf /home/cf
install -d -o cf -g cf -m 700 /home/cf/.ssh
printf '%s\n' "$AUTHORIZED_KEY" > /home/cf/.ssh/authorized_keys
chown cf:cf /home/cf/.ssh/authorized_keys
chmod 600 /home/cf/.ssh/authorized_keys
exec /usr/sbin/sshd -D -e

#!/bin/sh
# The bare worker's entrypoint (packaging/worker/Dockerfile): cf's sudo, which asks for a password (cf has none that
# works) unless SUDO is nopasswd; the stand-in for the download sites, whose own certificate authority it has the machine
# trust; and then sshd as on any worker.
set -eu
case "${SUDO:-password}" in
nopasswd) echo 'cf ALL=(ALL) NOPASSWD: ALL' ;;
*) echo 'cf ALL=(ALL) ALL' ;;
esac >/etc/sudoers.d/cf
/usr/local/lib/code-factory-stub/fakedownloads &
while [ ! -e /run/fakedownloads.ready ]; do sleep 0.1; done
exec /usr/local/sbin/worker-entrypoint

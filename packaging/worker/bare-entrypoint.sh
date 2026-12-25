#!/bin/sh
# The bare worker's entrypoint (packaging/worker/Dockerfile): the stand-in for the download sites, whose own certificate
# authority it has the machine trust, and then sshd as on any worker.
set -eu
/usr/local/lib/code-factory-stub/fakedownloads &
while [ ! -e /run/fakedownloads.ready ]; do sleep 0.1; done
exec /usr/local/sbin/worker-entrypoint

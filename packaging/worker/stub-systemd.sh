#!/bin/sh
# The bare worker's systemctl, loginctl and modprobe (packaging/worker/Dockerfile): a container has no systemd and may load
# no modules. Each only notes in /var/log/stand-ins what it was asked, and by whom. Lingering makes the user's runtime
# folder, which systemctl --user needs, as systemd does.
echo "$(id -un): ${0##*/} $*" >>/var/log/stand-ins
case "${0##*/} $1" in
"loginctl enable-linger") install -d -o "$2" -m 700 "/run/user/$(id -u "$2")" ;;
"systemctl --user") [ -w "$XDG_RUNTIME_DIR" ] ;;
esac

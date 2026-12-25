#!/bin/sh
# The bare worker's systemctl, loginctl and modprobe (packaging/worker/Dockerfile): a container has no systemd and may load
# no modules. Each notes in /var/log/stand-ins what it was asked, and by whom, but for questions. systemctl also masks a unit
# as systemd does, with a link to /dev/null, says so of one that is masked, and refuses to start it. Lingering makes the
# user's runtime folder, which systemctl --user needs, as systemd does.
units=/etc/systemd/system
masked() { [ "$(readlink "$units/$1")" = /dev/null ]; }
for last in "$@"; do :; done
case " $* " in
*" is-enabled "*) if masked "$last"; then echo masked; exit 1; else echo enabled; exit 0; fi ;;
*" is-active "*) exit 3 ;;
esac
echo "$(id -un): ${0##*/} $*" >>/var/log/stand-ins
case "${0##*/} $1" in
"loginctl enable-linger") install -d -o "$2" -m 700 "/run/user/$(id -u "$2")" ;;
"systemctl --user") [ -w "$XDG_RUNTIME_DIR" ] ;;
"systemctl mask")
	shift
	mkdir -p "$units"
	for u in "$@"; do masked "$u" || ln -s /dev/null "$units/$u" || exit 1; done
	;;
"systemctl --quiet") ! masked "$last" ;; # deb-systemd-invoke's start
esac

#!/bin/sh
# The package repositories of the bare worker (packaging/worker/Dockerfile), made in the folder $1 while its image is
# built, so apt itself is tested without the network:
#   distro          tmux, git, curl, make and libatomic1, as a distro with no gh package has them
#   distro-gh       a gh of the distro's own, beside those
#   cli.github.com, download.docker.com
#                   gh's and Docker's own repositories, signed, as fakedownloads serves them under those names
# Each package has one empty command, or for libatomic1 the library, of no use but to be found. Docker's are the least that
# can be set up: docker answers once dockerd-rootless-setuptool.sh has run in the user's own runtime folder. The daemons'
# start as they are installed, unless they are masked, with Debian's own helpers, as Docker's do.
set -eu
out=$1
work=$(mktemp -d)

# package <name> <version> <file it installs> [<what the file does> [<the units it starts>]], into the current folder.
package() {
	root=$work/$1-$2
	mkdir -p "$root/DEBIAN" "$root/$(dirname "$3")"
	printf '#!/bin/sh\n%s\n' "${4:-exit 1}" >"$root/$3"
	chmod 755 "$root/$3"
	printf 'Package: %s\nVersion: %s\nArchitecture: all\nMaintainer: code-factory tests <tests@example.com>\nDescription: a stand-in\n' "$1" "$2" >"$root/DEBIAN/control"
	if [ -n "${5:-}" ]; then
		{
			printf '#!/bin/sh\n'
			printf 'deb-systemd-helper unmask %s >/dev/null || true\n' $5
			printf 'deb-systemd-invoke start %s >/dev/null || true\n' "$5"
		} >"$root/DEBIAN/postinst"
		chmod 755 "$root/DEBIAN/postinst"
	fi
	dpkg-deb --root-owner-group --build "$root" . >/dev/null
}

# lists <suite> <component>: makes the current folder a signed repository of the packages in its pool.
lists() {
	for arch in amd64 arm64; do
		mkdir -p "dists/$1/$2/binary-$arch"
		apt-ftparchive packages pool >"dists/$1/$2/binary-$arch/Packages"
	done
	apt-ftparchive -o APT::FTPArchive::Release::Suite="$1" -o APT::FTPArchive::Release::Components="$2" \
		-o APT::FTPArchive::Release::Architectures="amd64 arm64" release "dists/$1" >"$work/Release"
	gpg --batch --clearsign -o "dists/$1/InRelease" "$work/Release"
}

docker=$out/download.docker.com/linux/debian
mkdir -p "$out/distro" "$out/distro-gh" "$out/cli.github.com/packages/pool" "$docker/pool"
cd "$out/distro"
package tmux 3.5 usr/bin/tmux
package git 1:2.47 usr/bin/git
package curl 8.14 usr/bin/curl
package make 4.4 usr/bin/make
package libatomic1 14.2 usr/lib/aarch64-linux-gnu/libatomic.so.1
package uidmap 4.17 usr/bin/newuidmap
package dbus-user-session 1.16 usr/lib/systemd/user/dbus.socket
apt-ftparchive packages . >Packages
cd "$out/distro-gh"
package gh 2.46-distro usr/bin/gh
apt-ftparchive packages . >Packages

export GNUPGHOME="$work/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --passphrase '' --quick-generate-key 'a stand-in' ed25519 sign never

cd "$out/cli.github.com/packages"
(cd pool && package gh 2.99 usr/bin/gh)
gpg --batch --export >githubcli-archive-keyring.gpg
lists stable main

cd "$docker"
(
	cd pool
	package docker-ce 5:29 usr/bin/dockerd 'exit 1' 'docker.service docker.socket'
	package docker-ce-cli 5:29 usr/bin/docker '[ "$1" = version ] && [ -e ~/.docker/rootless ] && [ -e "/run/user/$(id -u)/docker.sock" ] && exit 0
echo "Cannot connect to the Docker daemon" >&2
exit 1'
	package containerd.io 2.4 usr/bin/containerd 'exit 1' containerd.service
	package docker-buildx-plugin 0.39 usr/libexec/docker/cli-plugins/docker-buildx
	package docker-ce-rootless-extras 5:29 usr/bin/dockerd-rootless-setuptool.sh 'set -e
[ "$1" = install ] && [ "$(id -u)" != 0 ]
systemctl --user show-environment
touch "$XDG_RUNTIME_DIR/docker.sock"
mkdir -p ~/.docker
touch ~/.docker/rootless'
)
gpg --batch --armor --export >gpg
lists "$(. /etc/os-release && echo "$VERSION_CODENAME")" stable

#!/bin/sh
# The package repositories of the bare worker (packaging/worker/Dockerfile), made in the folder $1 while its image is
# built, so apt itself is tested without the network:
#   distro          tmux, git, curl, make and libatomic1, as a distro with no gh package has them
#   distro-gh       a gh of the distro's own, beside those
#   cli.github.com  gh's own repository, signed, as fakedownloads serves it under that name
# Each package has one empty command, or for libatomic1 the library, of no use but to be found.
set -eu
out=$1
work=$(mktemp -d)

# package <name> <version> <file it installs>, into the current folder.
package() {
	root=$work/$1-$2
	mkdir -p "$root/DEBIAN" "$root/$(dirname "$3")"
	printf '#!/bin/sh\nexit 1\n' >"$root/$3"
	chmod 755 "$root/$3"
	printf 'Package: %s\nVersion: %s\nArchitecture: all\nMaintainer: code-factory tests <tests@example.com>\nDescription: a stand-in\n' "$1" "$2" >"$root/DEBIAN/control"
	dpkg-deb --root-owner-group --build "$root" . >/dev/null
}

mkdir -p "$out/distro" "$out/distro-gh" "$out/cli.github.com/packages/pool"
cd "$out/distro"
package tmux 3.5 usr/bin/tmux
package git 1:2.47 usr/bin/git
package curl 8.14 usr/bin/curl
package make 4.4 usr/bin/make
package libatomic1 14.2 usr/lib/aarch64-linux-gnu/libatomic.so.1
apt-ftparchive packages . >Packages
cd "$out/distro-gh"
package gh 2.46-distro usr/bin/gh
apt-ftparchive packages . >Packages

cd "$out/cli.github.com/packages"
(cd pool && package gh 2.99 usr/bin/gh)
for arch in amd64 arm64; do
	mkdir -p "dists/stable/main/binary-$arch"
	apt-ftparchive packages pool >"dists/stable/main/binary-$arch/Packages"
done
apt-ftparchive -o APT::FTPArchive::Release::Suite=stable -o APT::FTPArchive::Release::Components=main \
	-o APT::FTPArchive::Release::Architectures="amd64 arm64" release dists/stable >"$work/Release"
export GNUPGHOME="$work/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --passphrase '' --quick-generate-key 'gh stand-in' ed25519 sign never
gpg --batch --export >githubcli-archive-keyring.gpg
gpg --batch --clearsign -o dists/stable/InRelease "$work/Release"

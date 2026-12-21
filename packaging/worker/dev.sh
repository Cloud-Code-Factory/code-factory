#!/bin/sh
# make worker-dev and make worker-dev-stop (docs/workers.md): a Linux worker on this machine, with the real
# claude and gh, for testing workers by hand.
#
#   dev.sh start  builds the image for this machine's CPU and (re)starts the container code-factory-worker: sshd on
#                 127.0.0.1:$WORKER_PORT (default 2222), letting in $WORKER_KEY (default ~/.ssh/id_ed25519.pub, else
#                 id_ecdsa.pub or id_rsa.pub); cf's home on the volume code-factory-worker-home and the host key on
#                 code-factory-worker-hostkeys, so sign-ins, clones and the host key survive a restart and a rebuild.
#                 Then prints the ~/.ssh/config block for cf-linux and how to sign in there once.
#   dev.sh stop   removes the container and keeps both volumes.
set -eu
name=code-factory-worker
image=code-factory-worker:dev
here=$(cd "$(dirname "$0")" && pwd)

case "${1:-}" in
start) ;;
stop)
	docker stop "$name" >/dev/null 2>&1 || true
	docker container rm "$name" >/dev/null 2>&1 || true
	echo "Stopped $name; the volumes $name-home and $name-hostkeys are kept."
	exit 0
	;;
*)
	echo "usage: $0 start|stop" >&2
	exit 2
	;;
esac

port=${WORKER_PORT:-2222}
key=${WORKER_KEY:-}
if [ -z "$key" ]; then
	for k in "$HOME/.ssh/id_ed25519.pub" "$HOME/.ssh/id_ecdsa.pub" "$HOME/.ssh/id_rsa.pub"; do
		if [ -f "$k" ]; then
			key=$k
			break
		fi
	done
fi
if [ -z "$key" ] || [ ! -f "$key" ]; then
	echo "No public key found: set WORKER_KEY to one (a .pub file)." >&2
	exit 1
fi
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*)
	echo "Unknown CPU: $(uname -m)" >&2
	exit 1
	;;
esac

docker build --platform "linux/$arch" --build-arg CLAUDE=real -t "$image" "$here"
docker stop "$name" >/dev/null 2>&1 || true
docker container rm "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --platform "linux/$arch" --restart unless-stopped \
	-p "127.0.0.1:$port:22" \
	-v "$name-home:/home/cf" -v "$name-hostkeys:/etc/ssh/host-keys" \
	-e "AUTHORIZED_KEY=$(cat "$key")" "$image" >/dev/null

cat <<EOF

$name is running (linux/$arch). Add this to ~/.ssh/config:

Host cf-linux
  HostName 127.0.0.1
  Port $port
  User cf
  IdentityFile ${key%.pub}
  IdentitiesOnly yes
  StrictHostKeyChecking accept-new

Sign in to gh and claude there once (the sign-ins stay on the $name-home volume):

  docker exec -it -u cf $name gh auth login
  docker exec -it -u cf $name claude auth login

That signs in the default account (~/.claude). Each named account a repo runs on uses the
same folder under cf's home as here (~/.claude-work on this machine is /home/cf/.claude-work
there): sign it in too, ideally to the same login as here, for example

  docker exec -it -u cf -e CLAUDE_CONFIG_DIR=/home/cf/.claude-work $name claude auth login

or, once the alias is in ~/.ssh/config:

  ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'

Settings > Workers lists each account, its folder on cf-linux and whether it is signed in there.

Then check: ssh cf-linux 'gh auth status && claude auth status'
Stop it with make worker-dev-stop (the volumes stay).
EOF

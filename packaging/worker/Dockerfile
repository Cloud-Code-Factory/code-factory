# A Linux worker (ADR 0007): sshd, tmux, git, node, gh and claude, for a user named cf whose authorized key comes from
# AUTHORIZED_KEY at run time. Remote forwarding is off, as on hosts that refuse ssh -R (Fly Sprites), so nothing
# comes to rely on it. The build argument CLAUDE picks the claude and gh:
#   real  the real claude (its install script) and gh (from GitHub's apt repository: Debian's own gh stays at the
#         release it shipped with), for testing by hand: make worker-dev
#   stub  the test harness's fakes (internal/testharness/fakeclaude, fakegh), built for Linux into stub/ in the build
#         context: the Go integration tests (internal/testworker) build it this way
#   bare  a machine nobody has readied: sshd, curl and sudo, and no tmux, git, gh, Node or claude, for the tests of
#         installing them. nodejs.org, claude.ai, dl.google.com, cli.github.com and download.docker.com are a stand-in there
#         (internal/testharness/fakedownloads), and so are the distro's packages (bare-packages.sh), on the machine itself
# Needs BuildKit (docker buildx), which skips the stage it doesn't use.
ARG CLAUDE=real

FROM debian:trixie-slim AS machine
ENV LANG=C.UTF-8
RUN apt-get update -q \
	&& apt-get install -yq --no-install-recommends openssh-server ca-certificates curl \
	&& rm -rf /var/lib/apt/lists/* \
	&& rm -f /etc/ssh/ssh_host_* \
	&& useradd --create-home --shell /bin/bash cf \
	&& usermod -p '*' cf
COPY sshd_config /etc/ssh/sshd_config.d/worker.conf
COPY entrypoint.sh /usr/local/sbin/worker-entrypoint
EXPOSE 22
ENTRYPOINT ["/usr/local/sbin/worker-entrypoint"]

FROM machine AS base
RUN apt-get update -q \
	&& apt-get install -yq --no-install-recommends openssh-client tmux git procps xz-utils libatomic1 \
	&& rm -rf /var/lib/apt/lists/*

# Node, which the plugin's scripts run on: nodejs.org's official Linux build, pinned to a version that meets
# engines.node in plugin/package.json (packaging/worker_node_test.sh checks it), each tarball checked against its
# SHA-256 from nodejs.org/dist/v<version>/SHASUMS256.txt. Its arm64 build needs Debian's libatomic1 (above).
ARG NODE_VERSION=26.15.1
ARG NODE_SHA256_AMD64=382e7f8a496c242fcfa2063d23d7904cb5b0629a6cb059e26548f047511e41ae
ARG NODE_SHA256_ARM64=47740c479c839dec174bfffccda8207540211c4d33031759fa168472f2fa6420
RUN case "$(dpkg --print-architecture)" in \
		amd64) arch=x64 sum="$NODE_SHA256_AMD64" ;; \
		arm64) arch=arm64 sum="$NODE_SHA256_ARM64" ;; \
		*) echo "no Node build for $(dpkg --print-architecture)" >&2; exit 1 ;; \
	esac \
	&& tarball="node-v$NODE_VERSION-linux-$arch.tar.xz" \
	&& curl -fsSLo "/tmp/$tarball" "https://nodejs.org/dist/v$NODE_VERSION/$tarball" \
	&& echo "$sum  /tmp/$tarball" | sha256sum -c - \
	&& tar -xJf "/tmp/$tarball" -C /usr/local --strip-components=1 --no-same-owner \
	&& rm -f "/tmp/$tarball" /usr/local/CHANGELOG.md /usr/local/LICENSE /usr/local/README.md \
	&& node --version

# The real claude is installed in cf's home, so it can update itself there, and it and its sign-in stay on the home's
# volume; /usr/local/bin/claude points at it, since a command run over ssh doesn't get ~/.local/bin on its PATH.
FROM base AS claude-real
RUN mkdir -p -m 755 /etc/apt/keyrings \
	&& curl -fsSL -o /etc/apt/keyrings/githubcli-archive-keyring.gpg https://cli.github.com/packages/githubcli-archive-keyring.gpg \
	&& chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg \
	&& echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
		>/etc/apt/sources.list.d/github-cli.list \
	&& apt-get update -q \
	&& apt-get install -yq --no-install-recommends gh \
	&& rm -rf /var/lib/apt/lists/* \
	&& gh --version
USER cf
RUN curl -fsSL https://claude.ai/install.sh | bash
USER root
RUN ln -s /home/cf/.local/bin/claude /usr/local/bin/claude && claude --version

FROM base AS claude-stub
COPY stub/fakeclaude stub/fakegh stub/fakedownloads /usr/local/lib/code-factory-stub/
COPY stub-claude.sh /usr/local/bin/claude
COPY stub-gh.sh /usr/local/bin/gh
# The default account has finished claude's first-run setup, as a worker readied by hand has: the readiness
# check reads ~/.claude.json for hasCompletedOnboarding.
RUN printf '{"hasCompletedOnboarding": true}\n' >/home/cf/.claude.json && chown cf:cf /home/cf/.claude.json && chmod 600 /home/cf/.claude.json

# The stand-in answers for the real sites' names (docker run --add-host), so what is tested is the very commands an
# operator sees, and nothing is fetched from the network.
FROM debian:trixie-slim AS bare-packages
RUN apt-get update -q && apt-get install -yq --no-install-recommends apt-utils gnupg && rm -rf /var/lib/apt/lists/*
COPY bare-packages.sh /
RUN /bare-packages.sh /packages

FROM machine AS claude-bare
RUN apt-get update -q && apt-get install -yq --no-install-recommends sudo && rm -rf /var/lib/apt/lists/* /etc/apt/sources.list.d/*
COPY --from=bare-packages /packages /usr/local/lib/code-factory-stub/packages
RUN echo 'deb [trusted=yes] file:/usr/local/lib/code-factory-stub/packages/distro ./' >/etc/apt/sources.list
COPY stub/fakeclaude stub/fakedownloads /usr/local/lib/code-factory-stub/
COPY stub-claude.sh bare-entrypoint.sh /usr/local/lib/code-factory-stub/
# What installing Docker asks of systemd and the kernel. Debian's image has a policy that keeps packages from starting
# anything, which a real machine hasn't. apt has dpkg look for commands in the system's own folders only.
COPY stub-systemd.sh /usr/bin/systemctl
COPY stub-systemd.sh /usr/bin/loginctl
COPY stub-systemd.sh /usr/bin/modprobe
RUN rm -f /usr/sbin/policy-rc.d && mkdir -p /run/systemd/system && touch /var/log/stand-ins && chmod 666 /var/log/stand-ins
ENTRYPOINT ["/usr/local/lib/code-factory-stub/bare-entrypoint.sh"]

FROM claude-${CLAUDE}

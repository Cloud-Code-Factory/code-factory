#!/bin/sh
# The stub worker's gh: the test harness's fake (internal/testharness/fakegh), serving $FAKE_GH_DIR/issues.json,
# with $FAKE_GH_DIR ~/.fake-gh unless set. The first call signs it in as "worker" (gh auth status, gh api user).
: "${FAKE_GH_DIR:=$HOME/.fake-gh}"
FAKE_ON_WORKER=1 # which gh auth login signs in
export FAKE_GH_DIR FAKE_ON_WORKER
mkdir -p "$FAKE_GH_DIR"
[ -f "$FAKE_GH_DIR/issues.json" ] || printf '{"me": "worker"}\n' > "$FAKE_GH_DIR/issues.json"
exec /usr/local/lib/code-factory-stub/fakegh "$@"

#!/bin/sh
# The stub worker's claude: the test harness's fake (internal/testharness/fakeclaude), recording under
# $FAKE_CLAUDE_DIR, which is ~/.fake-claude unless set. It reports a claude.ai sign-in and runs a session's hooks.
: "${FAKE_CLAUDE_DIR:=$HOME/.fake-claude}"
export FAKE_CLAUDE_DIR
mkdir -p "$FAKE_CLAUDE_DIR"
exec /usr/local/lib/code-factory-stub/fakeclaude "$@"

# One tmux connection is kept open, and a process per call is its fallback

Code Factory started a tmux process for every call on the Mac: several for each job's screen check, every 2 seconds. On a busy Mac starting a program is the slow part. So it now keeps one tmux client in control mode (`tmux -C`) attached to its own session, `code-factory`, and sends its calls over it (`internal/tmux/connection.go`). The tmux module's callers don't know: `Run` picks the way, and gives the same output and the same errors either way.

- **It is only a shortcut.** While it is down, being opened or refused, a call runs as a process of its own, as before. A process that got its answer has the connection opened in the background, and nobody waits for it: never before, since a client that comes as a tmux server starts can end it. After a failure the next try waits, from 1 second doubling to 1 minute. A tmux that refuses it (before 3.2, or without control mode) is logged once.
- **It starts nothing.** It is opened with `-N`, since `attach-session` alone would start a server, and attaches only to a session that is there. If tmux moves it to another session when its own ends, it is closed.
- **It leaves terminals alone.** Its flags are `ignore-size` and `no-output`, and it isn't counted among the clients showing a window, which the screen in use goes by.
- **It carries one call at a time.** A call that finds it busy for longer than a call normally takes (250 ms) runs as a process. So a call that hangs holds up no other, and when the connection has to be closed, only one call loses its answer.
- **A call that times out closes it**, and it is opened again after the next call, so a late answer has nobody to go to. Each call is followed by a line that prints a random word, which marks the end of its answers whatever a screen in them shows.
- **When it closes under a call**, that says nothing of the tmux server. A call that only asks is made again by a process, which is how the server is known to be gone. One that changes something isn't: it fails as a call that timed out does, as nothing says whether it was carried out.
- **It is used only for the server a new process would reach.** When the socket's file has been removed or replaced, the connection is closed, since it would go on talking to a server nothing else can reach.
- **Text is written so that tmux's parser gives back the same bytes**: quoted, with everything but plain characters as octal. A window opened over the connection is given Code Factory's own `PATH`, which tmux otherwise takes from the client only when it isn't attached.
- **Still processes of their own:** a browser terminal's attachment, and calls with data on standard input. **Workers are unchanged:** their calls share one SSH connection already (ADR [0007](0007-workers-over-plain-ssh.md)).

A call counts once for whether the Mac is slow, however it is made.

## Considered options

- **Go on starting a process for each call:** simplest, but it costs most when the Mac has least to spare.
- **Send many calls at once and match the answers by order:** faster in theory, but one that hangs would hold up all those behind it, and closing the connection would leave it unknown which of them were carried out. A call takes about a millisecond, so there is little to gain.
- **Speak tmux's socket protocol directly:** no client process at all, but the protocol is private to each tmux version.

## Consequences

- `tmux -L code-factory list-clients` shows one more client, and `list-sessions` shows the session as attached. Detaching it by hand does no harm: it is opened again.
- The tests' breakable tmux breaks calls on the connection too, line by line (`internal/testharness/tmuxbreak.go`).

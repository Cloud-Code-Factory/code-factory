package workers

// A Fly Sprite's keep-awake hold. A Sprite goes idle by connections, not processes, so a job's tmux window
// doesn't keep it awake: while the Mac sleeps, a job there would pause once the Sprite's idle timeout ran out.
// While a Sprite has jobs, a loop on the Sprite itself holds it awake with `fly sprites keep-awake --for 1h`, renewed
// well inside each hour, and releases the hold and ends once no job window is left, so the Sprite sleeps again.
// The loop runs on the Sprite rather than here because a hold renewed from this machine lapses after an hour of this
// machine sleeping. It authenticates with a Sprites API token kept on the Sprite (HoldTokenFile), given by the SSH's
// TokenSource and again once a hold is refused: by default FlyTokens, minted here from this machine's fly login,
// narrowed to that one Sprite (SPRITE_TOKEN here only when fly can't); for a cloud worker, CloudTokens, minted by
// Code Factory Cloud.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

const (
	// HoldSession is the tmux session the hold loop runs in on a Sprite, beside the jobs' session on their server.
	HoldSession = "code-factory-hold"
	// HoldTokenFile is where the Sprites API token is kept on a Sprite, under its home, readable by its user only.
	HoldTokenFile = ".code-factory/sprite-token"
	// holdLog is the loop's log on the Sprite, under its home: fly's own output, never the token.
	holdLog = ".code-factory/keep-awake.log"
	// HoldRefusedFile, on the Sprite under its home, says the loop's last hold failed, as with a token revoked or expired
	// since: the token there doesn't count (the readiness note shows when none can be given), and the Sprite is given a
	// new one, by the next read of its jobs (HoldRenewals) or the next job's start. The next hold that takes removes it.
	HoldRefusedFile = ".code-factory/keep-awake.refused"
	// holdRefusedAfter is how many holds in a row must fail before the loop marks the token refused.
	holdRefusedAfter = 3
	// holdGen, on the Sprite under its home, is bumped by each job's start (HoldAwake): a loop that finds it changed
	// holds the Sprite again at once, and one that was releasing as a job started holds it again rather than end.
	holdGen = ".code-factory/keep-awake.gen"
	// holdFor is how long each hold lasts: fly's longest.
	holdFor = "1h"
	// HoldRenew is how often the loop renews the hold, well inside holdFor; HoldEvery is how often it looks for jobs.
	HoldRenew = 20 * time.Minute
	HoldEvery = time.Minute
)

// SpriteNote is the note on a Fly Sprite worker that can't hold itself awake while it has jobs.
const SpriteNote = "This worker is a Fly Sprite that can't hold itself awake while it has jobs: while the Mac sleeps, a job there pauses once the Sprite's idle timeout runs out, and carries on when the Mac connects again. To keep jobs running, install fly on the Sprite and sign in to fly on the Mac (fly auth login), or start Code Factory with SPRITE_TOKEN set."

// spriteDomain is Fly's Sprites' domain.
const spriteDomain = "sprites.dev"

// IsSprite says whether host, a worker's SSH host, is a Fly Sprite: the Sprite domain, or a name under it.
func IsSprite(host string) bool {
	host = strings.ToLower(host)
	return host == spriteDomain || strings.HasSuffix(host, "."+spriteDomain)
}

// SpriteOf is the Sprite's name and organization from user, its SSH user NAME--default--ORG; false for any other.
func SpriteOf(user string) (name, org string, ok bool) {
	name, org, ok = strings.Cut(user, "--default--")
	if !ok || name == "" || org == "" {
		return "", "", false
	}
	return name, org, true
}

// Sprite is a Fly Sprite worker: the alias it's reached by, and its name and organization.
type Sprite struct{ Alias, Name, Org string }

// TokenSource is where a Sprite's keep-awake token comes from. Whatever the source, the token goes onto the
// Sprite over stdin, never into a log or onto a command line, and only onto the Sprite it was given for.
type TokenSource interface {
	// CanGive says whether the source can give sp a token. refused says sp's last token was refused, as with one
	// revoked or expired since: a source mustn't count on giving that token again.
	CanGive(ctx context.Context, sp Sprite, refused bool) bool
	// Token is a token for sp, one line; refused as for CanGive.
	Token(ctx context.Context, sp Sprite, refused bool) (string, error)
}

// tokens is the SSH's token source: Tokens, or else FlyTokens with its fly.
func (s SSH) tokens() TokenSource {
	if s.Tokens != nil {
		return s.Tokens
	}
	return FlyTokens{Fly: s.Fly}
}

// FlyTokens gives a Sprite a token from this machine: one fly mints from its login here, narrowed to that Sprite, or,
// only when fly can't, SPRITE_TOKEN here. After a refused hold only fly counts: SPRITE_TOKEN may be the very token
// refused.
type FlyTokens struct {
	Fly string // the fly binary here; "" is fly on PATH
}

func (f FlyTokens) fly() string {
	if f.Fly == "" {
		return "fly"
	}
	return f.Fly
}

// CanGive says whether SPRITE_TOKEN is set here (unless refused), or fly is signed in here.
func (f FlyTokens) CanGive(ctx context.Context, _ Sprite, refused bool) bool {
	if !refused && os.Getenv("SPRITE_TOKEN") != "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, f.fly(), "auth", "whoami").Run() == nil
}

// Token is one fly mints from its login here, narrowed to sp and named code-factory-<name> in the organization's
// Sprites tokens, or, only when fly can't, SPRITE_TOKEN here. The Sprite's jobs can read the token there, so a
// narrowed one is always tried first.
func (f FlyTokens) Token(ctx context.Context, sp Sprite, refused bool) (string, error) {
	t, err := f.mintNarrowed(ctx, sp.Name, sp.Org)
	if err != nil && !refused { // after a refused hold SPRITE_TOKEN may be the very token refused
		if env := strings.TrimSpace(os.Getenv("SPRITE_TOKEN")); env != "" {
			return env, nil
		}
	}
	return t, err
}

func (f FlyTokens) mintNarrowed(ctx context.Context, name, org string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.fly(), "tokens", "create", "sprites", "--org", org, "--sprite", name, "--name", "code-factory-"+name)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("fly tokens create sprites: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	t := strings.TrimSpace(string(out))
	// One line: fly prints a macaroon token as "FlyV1 fm2_…", with a space in it.
	if t == "" || strings.ContainsAny(t, "\r\n") {
		return "", errors.New("fly tokens create sprites printed no token")
	}
	return t, nil
}

// CloudTokens gives a cloud worker (ADR 0013) its token from Code Factory Cloud, which mints one narrowed to
// that one Sprite, each time it is asked: so after a refused hold the next start gets a new one from there, and fly
// here and SPRITE_TOKEN never stand in. Any other Sprite, self-run, gets its token from Else.
type CloudTokens struct {
	// Worker is the Code Factory Cloud ID of the cloud worker alias; false for any other worker.
	Worker func(alias string) (id string, ok bool)
	// SignedIn says whether this Mac is signed in to Code Factory Cloud, asking nothing of it.
	SignedIn func() bool
	// Mint is a keep-awake token for the cloud worker with this ID, minted by Code Factory Cloud.
	Mint func(ctx context.Context, id string) (string, error)
	// Else is every other Sprite's source; nil is FlyTokens with fly on PATH.
	Else TokenSource
}

func (c CloudTokens) other() TokenSource {
	if c.Else != nil {
		return c.Else
	}
	return FlyTokens{}
}

// CanGive says, for a cloud worker, whether this Mac is signed in to Code Factory Cloud.
func (c CloudTokens) CanGive(ctx context.Context, sp Sprite, refused bool) bool {
	if _, ok := c.Worker(sp.Alias); ok {
		return c.SignedIn()
	}
	return c.other().CanGive(ctx, sp, refused)
}

// Token is, for a cloud worker, a new one from Code Factory Cloud: one line.
func (c CloudTokens) Token(ctx context.Context, sp Sprite, refused bool) (string, error) {
	id, ok := c.Worker(sp.Alias)
	if !ok {
		return c.other().Token(ctx, sp, refused)
	}
	if !c.SignedIn() {
		return "", fmt.Errorf("this Mac isn't signed in to Code Factory Cloud, which gives cloud worker %s its keep-awake token", sp.Alias)
	}
	t, err := c.Mint(ctx, id)
	if err != nil {
		return "", fmt.Errorf("Code Factory Cloud's keep-awake token for %s: %w", sp.Alias, err)
	}
	if t = strings.TrimSpace(t); t == "" || strings.ContainsAny(t, "\r\n") {
		return "", fmt.Errorf("Code Factory Cloud gave no usable keep-awake token for %s", sp.Alias)
	}
	return t, nil
}

// target is the host and user ssh connects to for alias, as ssh -G works them out, "" each when it can't say, and
// whether it gets there through a proxy (ProxyJump or ProxyCommand).
func (s SSH) target(ctx context.Context, alias string) (host, user string, proxied bool) {
	args := []string{"-G", "--", alias}
	if s.Config != "" {
		args = append([]string{"-F", s.Config}, args...)
	}
	out, err := exec.CommandContext(ctx, s.bin(), args...).Output()
	if err != nil {
		return "", "", false
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), " ")
		switch k {
		case "hostname":
			host = strings.TrimSpace(v)
		case "user":
			user = strings.TrimSpace(v)
		case "proxyjump", "proxycommand":
			proxied = proxied || strings.TrimSpace(v) != "none"
		}
	}
	return host, user, proxied
}

// spriteProbe is the readiness probe's lines for a Sprite: whether fly is there (also in ~/.fly/bin, where fly's
// installer puts it) and whether its token is. The token itself is never printed.
const spriteProbe = `( PATH="$PATH:$HOME/.fly/bin"; command -v fly >/dev/null 2>&1 ) && echo "has fly"
[ -s "$HOME/` + HoldTokenFile + `" ] && [ ! -e "$HOME/` + HoldRefusedFile + `" ] && echo "sprite-token"
[ -e "$HOME/` + HoldRefusedFile + `" ] && echo "sprite-refused"
`

// canHold says whether the Sprite alias can hold itself awake, from what its probe found: fly is there, and its
// token is, or its token source can give it one. user is its SSH user, which names it.
func (s SSH) canHold(ctx context.Context, alias, user string, hasFly, hasToken, refused bool) bool {
	name, org, ok := SpriteOf(user)
	if !ok || !hasFly {
		return false
	}
	return hasToken || s.tokens().CanGive(ctx, Sprite{Alias: alias, Name: name, Org: org}, refused)
}

// holding has a one-place channel for each Sprite, by its ssh config and alias: full while a HoldAwake is under way on it.
var holding sync.Map

// HoldAwake starts the Sprite alias's hold loop, its jobs' tmux server being socket: it gives the Sprite its
// token first if it has none, or its last one was refused (from its token source), then (re)starts the loop in
// HoldSession, so a loop that was just ending as this job started doesn't leave the job without one. With no fly there
// every hold fails, whatever the token, so a refused one isn't replaced. A worker that isn't a Sprite is left alone.
// One runs at a time on each Sprite: a job's start beside a renewal (HoldRenewals) finds the token the other put there,
// rather than have a second one minted.
func (s SSH) HoldAwake(ctx context.Context, alias, socket string) error {
	host, user, _ := s.target(ctx, alias)
	if !IsSprite(host) {
		return nil
	}
	name, org, ok := SpriteOf(user)
	if !ok {
		return fmt.Errorf("the SSH user of %s, %q, isn't a Sprite's NAME--default--ORG", alias, user)
	}
	v, _ := holding.LoadOrStore([2]string{s.Config, alias}, make(chan struct{}, 1))
	turn := v.(chan struct{})
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		return fmt.Errorf("waiting for another keep-awake start on %s: %w", alias, ctx.Err())
	}
	out, err := s.Run(ctx, alias, `if [ -e "$HOME/`+HoldRefusedFile+`" ]; then PATH="$PATH:$HOME/.fly/bin"; `+
		`if command -v fly >/dev/null 2>&1; then echo refused; else echo no-fly; fi; elif [ -s "$HOME/`+HoldTokenFile+`" ]; then echo yes; fi; exit 0`)
	if err != nil {
		return err
	}
	have := strings.TrimSpace(string(out))
	if have == "no-fly" {
		return fmt.Errorf("fly isn't on %s, so it can't hold itself awake", alias)
	}
	if have != "yes" {
		tok, err := s.tokens().Token(ctx, Sprite{Alias: alias, Name: name, Org: org}, have == "refused")
		if err != nil {
			return err
		}
		// The token goes over stdin, never on a command line, into a file only the Sprite's user can read.
		if _, err := s.RunWith(ctx, alias, `umask 077; f="$HOME/`+HoldTokenFile+`"; mkdir -p "$HOME/`+path.Dir(HoldTokenFile)+`" && `+
			`cat > "$f.$$" && chmod 600 "$f.$$" && mv -f "$f.$$" "$f"`, strings.NewReader(tok+"\n")); err != nil {
			return fmt.Errorf("putting the Sprites token on %s: %w", alias, err)
		}
	}
	t := tmuxArgs(socket)
	// The generation is bumped first, so a loop already running holds the Sprite again (or, were it releasing, doesn't
	// end); one is started only when none runs, and a duplicate session from a start beside this one is no error. The
	// loop runs under /bin/sh, not tmux's default shell (a zsh would read =session as a command's path).
	hs := shellQuote("=" + HoldSession)
	script := fmt.Sprintf(`PATH="%s:$PATH:$HOME/.fly/bin"; export PATH; mkdir -p "$HOME/%s" && echo "$$-$(date +%%s)" > "$HOME/%s" || exit 1; `+
		`%s has-session -t %s 2>/dev/null || %s new-session -d -s %s -n hold /bin/sh -c %s || %s has-session -t %s`,
		s.SearchPath(), path.Dir(holdGen), holdGen, t, hs, t, HoldSession, shellQuote(HoldScript(socket, name, HoldRenew, HoldEvery)), t, hs)
	if have == "refused" {
		// The old token's mark goes last, once a loop runs: cut short before that, the Sprite is still seen to need this.
		script += ` && rm -f "$HOME/` + HoldRefusedFile + `"`
	}
	if _, err := s.Run(ctx, alias, script); err != nil {
		return fmt.Errorf("starting the keep-awake hold on %s: %w", alias, err)
	}
	return nil
}

// tmuxArgs is tmux on the jobs' server, socket (tmux -L), for a shell; "" is the default server.
func tmuxArgs(socket string) string {
	if socket == "" {
		return "tmux"
	}
	return "tmux -L " + shellQuote(socket)
}

// HoldScript is the hold loop for the Sprite name, whose jobs' tmux server is socket. Every so often (every) it counts
// the job windows in the jobs' session: live panes that are neither the session's first window (home) nor a blank
// terminal. While there is one, it holds the Sprite awake for holdFor, renewed once renew has passed since the last
// hold that took (and at once after the Sprite resumes, its clock having moved on); a failed one is tried again next
// time, and holdRefusedAfter failed in a row with one token mark it refused (HoldRefusedFile) until one takes, so a passing failure
// (the network not up yet after a resume, the API down a moment) doesn't have the next job's start mint another token.
// Once there is none, or the tmux server is gone, it releases the hold and ends. fly reads the token from the
// environment, for its command alone; its output goes to holdLog.
func HoldScript(socket, name string, renew, every time.Duration) string {
	t := tmuxArgs(socket)
	return fmt.Sprintf(`PATH="$PATH:$HOME/.fly/bin"; export PATH
tok="$HOME/%[1]s"; log="$HOME/%[2]s"; bad="$HOME/%[10]s"; genf="$HOME/%[12]s"; last=0; fails=0
t=$(cat "$tok" 2>/dev/null)
gen=$(cat "$genf" 2>/dev/null)
fly_() { SPRITE_TOKEN=$(cat "$tok" 2>/dev/null) fly sprites keep-awake "$@" %[3]s >>"$log" 2>&1; }
while :; do
	n=$(cat "$tok" 2>/dev/null); [ "$n" = "$t" ] || { t=$n; fails=0; } # a new token: the old one's failures aren't its
	g=$(cat "$genf" 2>/dev/null); [ "$g" = "$gen" ] || { gen=$g; last=0; }
	n=0
	for w in $(%[4]s list-windows -t '=%[5]s' -F '#{pane_dead}:#{%[6]s}:#{window_name}' 2>/dev/null | tr ' ' '_'); do
		case "$w" in 0::home) ;; 0::*) n=$((n+1)) ;; esac
	done
	if [ "$n" -eq 0 ]; then
		echo "$(date -u) no jobs: releasing" >>"$log"
		fly_ --release
		g=$(cat "$genf" 2>/dev/null)
		[ "$g" = "$gen" ] && exit 0
		gen=$g; last=0; continue # a job started meanwhile: hold again
	fi
	now=$(date +%%s)
	if [ $((now - last)) -ge %[7]d ]; then
		if fly_ --for %[8]s; then
			last=$now; fails=0; rm -f "$bad"
		else
			fails=$((fails+1)); [ "$fails" -ge %[11]d ] && : >"$bad"
		fi
	fi
	sleep %[9]d
done
`, HoldTokenFile, holdLog, shellQuote(name), t, sessions.TmuxSession, tmux.TerminalOption,
		int(renew.Seconds()), holdFor, max(1, int(every.Seconds())), HoldRefusedFile, holdRefusedAfter, holdGen)
}

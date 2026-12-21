package cloud_test

import (
	"context"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A cloud worker's keep-awake token comes from Code Factory Cloud, narrowed to that one worker's Sprite: each
// ask mints a new one, and a worker it doesn't have answers CodeNotFound.
func TestKeepAwakeToken(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 2})
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	ctx := context.Background()
	if _, err := c.KeepAwakeToken(ctx, "cw_x"); !cloud.Is(err, cloud.CodeSignedOut) {
		t.Errorf("signed out: %v", err)
	}
	if len(fake.Requests()) != 0 {
		t.Errorf("a request signed out: %+v", fake.Requests())
	}
	fake.SignInAfter(0)
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	w, err := c.CreateWorker(ctx, "forge", "ssh-ed25519 AAAA test")
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.KeepAwakeToken(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.KeepAwakeToken(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || first == second {
		t.Errorf("tokens %q then %q: want a new one each time", first, second)
	}
	got := fake.KeepAwakeTokens()
	if len(got) != 2 || got[0] != (testharness.KeepAwakeToken{Worker: "forge", Token: first}) || got[1].Token != second {
		t.Errorf("the fake minted %+v", got)
	}
	if _, err := c.KeepAwakeToken(ctx, "cw_gone"); !cloud.Is(err, cloud.CodeNotFound) {
		t.Errorf("no such worker: %v", err)
	}
}

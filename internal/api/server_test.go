package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/pkg/client"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

type nopEnforcer struct{ applied bool }

func (n *nopEnforcer) Apply(core.Spec) error  { n.applied = true; return nil }
func (n *nopEnforcer) Ensure(core.Spec) error { n.applied = true; return nil }
func (n *nopEnforcer) Clear() error           { n.applied = false; return nil }

// setup starts the server on a real Unix socket and returns a client pointed at it.
func setup(t *testing.T) (*client.Client, *Server, *nopEnforcer) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ot-api")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	database, err := db.OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	enf := &nopEnforcer{}
	srv := New(core.New(database, enf))
	sock := filepath.Join(dir, "api.sock")
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Shutdown(context.Background()) })

	fi, err := os.Stat(sock)
	if err != nil || fi.Mode().Perm() != 0666 {
		t.Fatalf("socket perms = %v, %v", fi.Mode().Perm(), err)
	}
	return client.New(sock), srv, enf
}

func wantCode(t *testing.T, err error, code model.ErrorCode) {
	t.Helper()
	if got := client.CodeOf(err); got != code {
		t.Fatalf("err = %v (code %q), want %q", err, got, code)
	}
}

func TestBlockLifecycleOverSocket(t *testing.T) {
	c, _, enf := setup(t)
	ctx := context.Background()

	st, err := c.Status(ctx)
	// A new database only holds the built-in YouTube block.
	if err != nil || len(st.Blocks) != 1 || st.Blocks[0].Name != model.YouTubeBlock {
		t.Fatalf("initial status = %+v, %v", st, err)
	}

	if err := c.CreateBlock(ctx, "social media"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, c.CreateBlock(ctx, "social media"), model.ErrAlreadyExists)
	wantCode(t, c.Start(ctx, "social media", model.StartRequest{}), model.ErrEmptyBlock)
	wantCode(t, c.AddApps(ctx, "social media", []string{"turkey"}), model.ErrUnsafeAppName)

	if err := c.AddSites(ctx, "social media", []string{"https://reddit.com/r/golang"}); err != nil {
		t.Fatal(err)
	}
	if err := c.AddApps(ctx, "social media", []string{"discord"}); err != nil {
		t.Fatal(err)
	}
	b, err := c.GetBlock(ctx, "social media")
	if err != nil || len(b.Sites) != 1 || b.Sites[0] != "reddit.com" || len(b.Apps) != 1 {
		t.Fatalf("block = %+v, %v", b, err)
	}
	_, err = c.GetBlock(ctx, "missing")
	wantCode(t, err, model.ErrNotFound)

	if err := c.Start(ctx, "social media", model.StartRequest{DurationSec: 3600}); err != nil {
		t.Fatal(err)
	}
	if !enf.applied {
		t.Fatal("layers should be applied")
	}
	st, _ = c.Status(ctx)
	sm := st.Blocks[slices.IndexFunc(st.Blocks, func(b model.BlockSummary) bool { return b.Name == "social media" })]
	if !sm.Active || sm.ExpiresAt == nil {
		t.Fatalf("status = %+v", sm)
	}
	wantCode(t, c.RemoveBlock(ctx, "social media"), model.ErrBlockActive)

	if err := c.Stop(ctx, "social media"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveApps(ctx, "social media", []string{"discord"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveBlock(ctx, "social media"); err != nil {
		t.Fatal(err)
	}
}

func TestUnlockChallenge(t *testing.T) {
	c, srv, enf := setup(t)
	ctx := context.Background()

	c.CreateBlock(ctx, "b")
	c.AddSites(ctx, "b", []string{"a.com"})
	if err := c.Start(ctx, "b", model.StartRequest{Lock: true, LockChars: 12}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, c.Stop(ctx, "b"), model.ErrLocked)

	// No challenge issued.
	_, err := c.Unlock(ctx, "b", "nope", "x")
	wantCode(t, err, model.ErrChallengeFailed)

	ch, err := c.NewChallenge(ctx, "b")
	if err != nil || ch.Length != 12 || len(ch.Text) != 12 || ch.ID == "" {
		t.Fatalf("challenge = %+v, %v", ch, err)
	}

	// Wrong: result OK=false, and the challenge is consumed.
	res, err := c.Unlock(ctx, "b", ch.ID, ch.Text[:5])
	if err != nil || res.OK || res.TypedLen != 5 || res.RequiredLen != 12 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	_, err = c.Unlock(ctx, "b", ch.ID, ch.Text)
	wantCode(t, err, model.ErrChallengeFailed)

	// Expired challenge.
	ch, _ = c.NewChallenge(ctx, "b")
	srv.now = func() time.Time { return time.Now().Add(ChallengeTTL + time.Second) }
	_, err = c.Unlock(ctx, "b", ch.ID, ch.Text)
	wantCode(t, err, model.ErrChallengeFailed)
	srv.now = time.Now

	// Correct.
	ch, _ = c.NewChallenge(ctx, "b")
	res, err = c.Unlock(ctx, "b", ch.ID, ch.Text)
	if err != nil || !res.OK {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if enf.applied {
		t.Fatal("layers should have been removed")
	}
	_, err = c.NewChallenge(ctx, "b")
	wantCode(t, err, model.ErrNotActive)
}

func TestSchedulesOverSocket(t *testing.T) {
	c, _, _ := setup(t)
	ctx := context.Background()
	c.CreateBlock(ctx, "work")

	_, err := c.CreateSchedule(ctx, model.Schedule{Block: "work", Days: 0, StartMin: 60, EndMin: 120})
	wantCode(t, err, model.ErrInvalid)

	sc, err := c.CreateSchedule(ctx, model.Schedule{Block: "work", Days: model.Weekdays, StartMin: 540, EndMin: 1020, Locked: true})
	if err != nil || sc.ID == 0 {
		t.Fatalf("schedule = %+v, %v", sc, err)
	}
	list, err := c.Schedules(ctx)
	if err != nil || len(list) != 1 || list[0].LockChars != 300 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	// A locked schedule is only removed through the typing challenge.
	wantCode(t, c.DeleteSchedule(ctx, sc.ID), model.ErrLocked)
	wantCode(t, c.RemoveBlock(ctx, "work"), model.ErrLocked)
	if _, err := c.UnlockSchedule(ctx, sc.ID, "bogus", "x"); err == nil {
		t.Fatal("unlock without a challenge accepted")
	}
	ch, err := c.NewScheduleChallenge(ctx, sc.ID)
	if err != nil || ch.Length != 300 {
		t.Fatalf("challenge = %+v, %v", ch, err)
	}
	if res, err := c.UnlockSchedule(ctx, sc.ID, ch.ID, "wrong"); err != nil || res.OK {
		t.Fatalf("wrong input: %+v, %v", res, err)
	}
	ch, _ = c.NewScheduleChallenge(ctx, sc.ID)
	if res, err := c.UnlockSchedule(ctx, sc.ID, ch.ID, ch.Text); err != nil || !res.OK {
		t.Fatalf("right input: %+v, %v", res, err)
	}
	wantCode(t, c.DeleteSchedule(ctx, sc.ID), model.ErrNotFound)

	free, err := c.CreateSchedule(ctx, model.Schedule{Block: "work", Days: model.Weekdays, StartMin: 540, EndMin: 1020})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSchedule(ctx, free.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = c.Schedules(ctx)
	if len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestUnavailable(t *testing.T) {
	c := client.New(filepath.Join(t.TempDir(), "missing.sock"))
	_, err := c.Status(context.Background())
	if err == nil || !errors.Is(err, client.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestRedirectOverSocket(t *testing.T) {
	c, _, _ := setup(t)
	ctx := context.Background()
	wantCode(t, c.AddRedirectURLs(ctx, []string{"ftp://x.org"}), model.ErrInvalid)
	if err := errors.Join(
		c.AddRedirectURLs(ctx, []string{"a.org", "b.org"}),
		c.RemoveRedirectURLs(ctx, []string{"a.org"}),
		c.SetRedirectRandom(ctx, true),
	); err != nil {
		t.Fatal(err)
	}
	st, err := c.Status(ctx)
	if err != nil || st.Redirect == nil || !st.Redirect.Random || !slices.Equal(st.Redirect.URLs, []string{"https://b.org"}) {
		t.Fatalf("redirect = %+v, %v", st.Redirect, err)
	}
}

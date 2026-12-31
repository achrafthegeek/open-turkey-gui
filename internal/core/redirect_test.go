package core

import (
	"slices"
	"testing"

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

func TestRedirectSettings(t *testing.T) {
	svc, _, _ := newTestService(t)
	for _, bad := range []string{"", "ftp://a.com/x", "javascript:alert(1)", "nodots", "https://", "file:///etc/passwd"} {
		wantCode(t, svc.AddRedirectURLs([]string{bad}), model.ErrInvalid)
	}
	must(t, svc.AddRedirectURLs([]string{"Duolingo.com/", "https://en.wikipedia.org/wiki/Special:Random", "http://localhost:3000"}))
	must(t, svc.AddRedirectURLs([]string{"https://duolingo.com"})) // already there
	must(t, svc.SetRedirectRandom(true))

	st, err := svc.Redirect()
	must(t, err)
	want := []string{"https://duolingo.com", "https://en.wikipedia.org/wiki/Special:Random", "http://localhost:3000"}
	if !slices.Equal(st.URLs, want) || !st.Random || st.Active {
		t.Fatalf("redirect = %+v", st)
	}
	must(t, svc.RemoveRedirectURLs([]string{"duolingo.com"}))
	wantCode(t, svc.RemoveRedirectURLs([]string{"duolingo.com"}), model.ErrNotFound)
}

func TestRedirectSkipsBlockedTargets(t *testing.T) {
	svc, _, _ := newTestService(t)
	enf := &LogEnforcer{}
	svc.enf = enf
	must(t, svc.CreateBlock("social"))
	must(t, svc.AddSites("social", []string{"reddit.com"}))
	must(t, svc.Start("social", model.StartRequest{Lock: true, LockChars: 5}))
	if enf.RedirectState().Active {
		t.Fatal("no links: must be off")
	}

	// Applied at once, even while locked: it can't unblock anything.
	must(t, svc.AddRedirectURLs([]string{"old.reddit.com", "a.org"}))
	if !slices.Equal(enf.spec.RedirectTo, []string{"https://a.org"}) {
		t.Fatalf("targets = %v", enf.spec.RedirectTo)
	}
	st, err := svc.Status()
	must(t, err)
	if !st.Redirect.Active || !slices.Equal(st.Redirect.Skipped, []string{"https://old.reddit.com"}) {
		t.Fatalf("status = %+v", st.Redirect)
	}
	must(t, svc.RemoveRedirectURLs([]string{"a.org"}))
	if enf.RedirectState().Active {
		t.Fatal("only a blocked link left: must be off")
	}
}

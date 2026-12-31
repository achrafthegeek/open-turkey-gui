package core

import (
	"net/url"
	"slices"
	"strings"

	"github.com/achrafthegeek/open-turkey-gui/internal/blocker"
	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// maxRedirectURL caps the length of a redirect URL.
const maxRedirectURL = 2048

// Changing the redirect is allowed even while a block is locked: whatever the
// list says, blocked sites stay blocked, because URLs covered by an active
// block are skipped (see usableTargets).

// AddRedirectURLs adds places to go to when a blocked website is opened.
// "example.com" is taken as "https://example.com".
func (s *Service) AddRedirectURLs(urls []string) error {
	clean, err := redirectURLs(urls)
	if err != nil {
		return err
	}
	return s.changeRedirect(func() error { return s.db.AddRedirectURLs(clean) })
}

// RemoveRedirectURLs removes URLs from the redirect list.
func (s *Service) RemoveRedirectURLs(urls []string) error {
	clean, err := redirectURLs(urls)
	if err != nil {
		return err
	}
	return s.changeRedirect(func() error {
		have, _, err := s.db.RedirectConfig()
		if err != nil {
			return err
		}
		for _, u := range clean {
			if !slices.Contains(have, u) {
				return newErr(model.ErrNotFound, "'%s' is not in the redirect list", u)
			}
		}
		return s.db.RemoveRedirectURLs(clean)
	})
}

// SetRedirectRandom picks a random URL each time (true) or goes down the list
// in order (false).
func (s *Service) SetRedirectRandom(random bool) error {
	return s.changeRedirect(func() error { return s.db.SetRedirectRandom(random) })
}

// Redirect returns the redirect's settings and state.
func (s *Service) Redirect() (model.RedirectStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.redirectStatus()
}

func (s *Service) redirectStatus() (model.RedirectStatus, error) {
	urls, random, err := s.db.RedirectConfig()
	if err != nil {
		return model.RedirectStatus{}, err
	}
	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return model.RedirectStatus{}, err
	}
	_, skipped := usableTargets(urls, blockedDomains(active))
	st := model.RedirectStatus{
		RedirectConfig: model.RedirectConfig{URLs: nonNil(urls), Random: random},
		Skipped:        nonNil(skipped),
	}
	if r, ok := s.enf.(redirectReporter); ok {
		if state := r.RedirectState(); state != nil {
			st.RedirectState = *state
		}
	}
	return st, nil
}

// changeRedirect saves a change and applies it if this process runs the
// redirect server (the daemon). Otherwise the daemon picks it up on its next
// cycle.
func (s *Service) changeRedirect(save func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := save(); err != nil {
		return err
	}
	if r, ok := s.enf.(redirectReporter); !ok || r.RedirectState() == nil {
		return nil
	}
	active, err := s.db.GetActiveBlocks()
	if err != nil || len(active) == 0 {
		return err
	}
	spec, err := s.specOf(active)
	if err != nil {
		return err
	}
	return s.enf.Ensure(spec)
}

// usableTargets splits urls into the ones that can be used now and the ones an
// active block covers: going there would only lead back to the redirect.
func usableTargets(urls, domains []string) (usable, skipped []string) {
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || blocker.Covers(domains, u.Hostname()) {
			skipped = append(skipped, raw)
			continue
		}
		usable = append(usable, raw)
	}
	return usable, skipped
}

func blockedDomains(active []db.ActiveBlockDetail) []string {
	var domains []string
	for _, b := range active {
		domains = append(domains, b.Sites...)
	}
	return uniqueSorted(domains)
}

// redirectURLs validates and normalizes user-supplied URLs.
func redirectURLs(in []string) ([]string, error) {
	var out []string
	for _, raw := range trimNonEmpty(in) {
		full := raw
		if !strings.Contains(full, "://") {
			full = "https://" + full
		}
		u, err := url.Parse(full)
		if err != nil || u.Hostname() == "" || len(full) > maxRedirectURL {
			return nil, newErr(model.ErrInvalid, "'%s' is not a valid web address", raw)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return nil, newErr(model.ErrInvalid, "'%s' is not a web address (only http:// and https:// work)", raw)
		}
		if !strings.Contains(u.Hostname(), ".") && !strings.Contains(u.Hostname(), ":") && u.Hostname() != "localhost" {
			return nil, newErr(model.ErrInvalid, "'%s' is not a valid web address", raw)
		}
		u.Host = strings.ToLower(u.Host)
		if u.Path == "/" && u.RawQuery == "" && u.Fragment == "" {
			u.Path = "" // "https://a.com/" and "https://a.com" are the same page
		}
		out = append(out, u.String())
	}
	if len(out) == 0 {
		return nil, newErr(model.ErrInvalid, "no web address given")
	}
	return out, nil
}

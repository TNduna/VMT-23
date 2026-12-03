package server

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/TNduna/VMT-23/selfupdate"
)

// releaseCache protects GitHub API quota: unauthenticated requests are limited to
// 60/hour/IP, while the top bar's "new version" indicator checks on every full page
// load. If caching breaks, opening a few tabs exhausts the quota and subsequent
// real update checks fail.

func newTestCache(fetch func(context.Context, *http.Client) (*selfupdate.Release, error)) *releaseCache {
	return &releaseCache{fetch: fetch}
}

func TestReleaseCacheServesFromCache(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return &selfupdate.Release{TagName: "v0.3.8"}, nil
	})

	for range 5 {
		rel, err := c.get(t.Context(), nil, false, "")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if rel.TagName != "v0.3.8" {
			t.Fatalf("TagName = %q", rel.TagName)
		}
	}
	if calls != 1 {
		t.Errorf("5 queries should hit origin only once, got %d", calls)
	}
}

func TestReleaseCacheForceBypasses(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return &selfupdate.Release{TagName: "v0.3.8"}, nil
	})

	if _, err := c.get(t.Context(), nil, false, ""); err != nil {
		t.Fatal(err)
	}
	// Clicking "Check for Updates" must fetch a fresh result; otherwise newly published
	// versions would stay hidden until the cache expires.
	if _, err := c.get(t.Context(), nil, true, ""); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("force should bypass cache: expected 2 origin calls, got %d", calls)
	}
}

func TestReleaseCacheExpiresAfterTTL(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return &selfupdate.Release{TagName: "v0.3.8"}, nil
	})

	if _, err := c.get(t.Context(), nil, false, ""); err != nil {
		t.Fatal(err)
	}
	// Move the cached timestamp back just past expiry to simulate TTL expiration.
	c.at = time.Now().Add(-releaseTTL - time.Second)
	if _, err := c.get(t.Context(), nil, false, ""); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("should refetch after TTL expires: expected 2 calls, got %d", calls)
	}
}

func TestReleaseCacheUsesShorterTTLForErrors(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return nil, errors.New("github unreachable")
	})

	if _, err := c.get(t.Context(), nil, false, ""); err == nil {
		t.Fatal("expected an error")
	}
	// Failure results should also be cached briefly; otherwise every page load waits for a timeout when GitHub is unreachable.
	if _, err := c.get(t.Context(), nil, false, ""); err == nil {
		t.Fatal("expected an error")
	}
	if calls != 1 {
		t.Errorf("errors should be cached briefly: expected 1 origin call, got %d", calls)
	}

	// Error TTL must be significantly shorter than success TTL so recovery is quick once the network returns.
	if releaseErrTTL >= releaseTTL {
		t.Fatalf("error TTL(%v) must be shorter than success TTL(%v)", releaseErrTTL, releaseTTL)
	}
	c.at = time.Now().Add(-releaseErrTTL - time.Second)
	if _, err := c.get(t.Context(), nil, false, ""); err == nil {
		t.Fatal("expected an error")
	}
	if calls != 2 {
		t.Errorf("should retry after error TTL expires: expected 2 calls, got %d", calls)
	}
}

func TestReleaseCacheDoesNotPoisonOnCallerCancel(t *testing.T) {
	good := &selfupdate.Release{TagName: "v0.3.8"}
	c := newTestCache(func(ctx context.Context, _ *http.Client) (*selfupdate.Release, error) {
		return good, nil
	})
	if _, err := c.get(t.Context(), nil, false, ""); err != nil {
		t.Fatal(err)
	}

	// Closing a browser tab cancels the request. That does not mean GitHub is broken, so
	// "canceled" must never be written into the cache — otherwise every visitor over the next
	// 30 minutes would receive a spurious error.
	c.fetch = func(ctx context.Context, _ *http.Client) (*selfupdate.Release, error) {
		return nil, ctx.Err()
	}
	c.at = time.Now().Add(-releaseTTL - time.Second) // expire cache to force origin fetch

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.get(ctx, nil, false, ""); err == nil {
		t.Fatal("should propagate error when caller context is canceled")
	}

	// Key invariant: the canceled call leaves no trace — neither a cached "canceled" error
	// nor loss of the previous good release.
	if c.err != nil {
		t.Fatalf("cancellation error must not be cached, got %v", c.err)
	}
	if c.rel == nil || c.rel.TagName != "v0.3.8" {
		t.Fatalf("cache should preserve previous good release, got %+v", c.rel)
	}

	// Since the canceled call fetched no new data, the next caller should refetch from origin
	// and succeed without being affected by the prior cancellation.
	c.fetch = func(context.Context, *http.Client) (*selfupdate.Release, error) {
		return good, nil
	}
	rel, err := c.get(t.Context(), nil, false, "")
	if err != nil {
		t.Fatalf("subsequent normal request after cancellation should not fail: %v", err)
	}
	if rel == nil || rel.TagName != "v0.3.8" {
		t.Fatalf("should receive normal release, got %+v", rel)
	}
}

func TestReleaseCacheChangesWithNetwork(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("direct unavailable")
		}
		return &selfupdate.Release{TagName: "v0.3.21"}, nil
	})
	if _, err := c.get(t.Context(), nil, false, ""); err == nil {
		t.Fatal("expected direct error")
	}
	if _, err := c.get(t.Context(), nil, false, "http://localhost:7897"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.get(t.Context(), nil, false, "http://localhost:7897"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("same proxy should reuse cache; calls=%d", calls)
	}
	if _, err := c.get(t.Context(), nil, false, ""); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("switching back to direct must refetch; calls=%d", calls)
	}
}

func TestUpdateSettingsValidation(t *testing.T) {
	for _, tc := range []struct {
		proxy string
		valid bool
	}{
		{"", true}, {" http://127.0.0.1:7897 ", true}, {"localhost:7897", false},
	} {
		cfg := updateSettings{Proxy: tc.proxy}
		if err := cfg.validate(); (err == nil) != tc.valid {
			t.Errorf("validation: %v", err)
		}
	}
}


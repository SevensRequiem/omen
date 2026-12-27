package cmd

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
)

// The interface calls these from several goroutines at once.
func TestTUIEnv(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	if _, _, err := run(t, "--db", db, "profile", "set", "me", "1990-05-17"); err != nil {
		t.Fatal(err)
	}
	env := tuiEnv(rootCmd)
	ctx := context.Background()
	natal, _ := oracle.Find("natal")
	flip, _ := oracle.Find("flip")
	var wg sync.WaitGroup
	wg.Go(func() {
		if out, err := env.Cast(natal, url.Values{"profile": {"me"}}); err != nil || !strings.Contains(out, "Natal chart for 1990-05-17") {
			t.Errorf("natal: %v %q", err, out)
		}
		if _, err := env.Cast(flip, url.Values{}); err != nil {
			t.Errorf("flip: %v", err)
		}
	})
	wg.Go(func() {
		if ps, err := env.Profiles(ctx); err != nil || len(ps) != 1 {
			t.Errorf("profiles: %v %v", ps, err)
		}
		if err := env.CopyProfile(ctx, "me", "two"); err != nil {
			t.Errorf("copy: %v", err)
		}
	})
	wg.Go(func() {
		if _, err := env.Readings(ctx, history.Query{Limit: 5}); err != nil {
			t.Errorf("readings: %v", err)
		}
	})
	wg.Wait()
	if env.Status != nil || env.Install != nil || env.OpenPage != nil {
		t.Error("daemon functions wired before there is a daemon")
	}

	// A journal that can't be written is reported in the reading, not on stderr.
	if _, _, err := run(t, "--db", brokenDB(t), "flip"); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiEnv(rootCmd).Cast(flip, url.Values{}); err != nil || !strings.Contains(out, "history not saved") {
		t.Errorf("warning: %v %q", err, out)
	}

	if _, _, err := run(t, "--no-history", "flip"); err != nil {
		t.Fatal(err)
	}
	if off := tuiEnv(rootCmd); off.Profiles != nil || off.Readings != nil {
		t.Error("--no-history left the store reachable")
	}
}

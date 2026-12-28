package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// magpie model suffix off has the agents' lists name models alone, on
// names them with their providers again (#335), own all but the names the
// user gave (#92); anything else is refused.
func TestModelSuffixCmd(t *testing.T) {
	groupsHome(t)
	catalog.Changed = nil // no agent's files are rewritten here
	if err := modelCmd([]string{"suffix"}); err != nil {
		t.Fatal(err)
	}
	if err := modelCmd([]string{"suffix", "off"}); err != nil || !settings.Load().PlainNames {
		t.Fatal(err, settings.Load().PlainNames)
	}
	if err := modelCmd([]string{"suffix"}); err != nil {
		t.Fatal(err)
	}
	if err := modelCmd([]string{"suffix", "on"}); err != nil || settings.Load().PlainNames {
		t.Fatal(err, settings.Load().PlainNames)
	}
	// own: a name the user gave just as they wrote it, the others with
	// their provider's (#92)
	if err := modelCmd([]string{"suffix", "own"}); err != nil || provider.SuffixMode() != provider.SuffixOwn {
		t.Fatal(err, provider.SuffixMode())
	}
	if err := modelCmd([]string{"suffix"}); err != nil {
		t.Fatal(err)
	}
	if err := modelCmd([]string{"suffix", "on"}); err != nil || provider.SuffixMode() != provider.SuffixOn {
		t.Fatal(err, provider.SuffixMode())
	}
	if err := modelCmd([]string{"suffix", "maybe"}); err == nil {
		t.Fatal("took maybe")
	}
}

// magpie model suffix id names each model by its id (#8645), over the
// mode it was set from, which on gives back; an agent takes it alone too.
func TestModelSuffixIDCmd(t *testing.T) {
	groupsHome(t)
	catalog.Changed = nil
	for _, args := range [][]string{{"suffix", "off"}, {"suffix", "id"}, {"suffix"}} {
		if err := modelCmd(args); err != nil {
			t.Fatal(args, err)
		}
	}
	if s := settings.Load(); provider.SuffixMode() != provider.SuffixID || !s.IDNames || !s.PlainNames {
		t.Fatalf("id: %q %+v", provider.SuffixMode(), s)
	}
	if err := modelCmd([]string{"suffix", "on"}); err != nil || provider.SuffixMode() != provider.SuffixOn || settings.Load().IDNames {
		t.Fatal(err, provider.SuffixMode())
	}
}

// magpie model suffix first names each model after its provider (Sinian__
// on X), over the mode it was set from, which on gives back; it and id
// turn each other off, and an agent takes it alone too.
func TestModelSuffixFirstCmd(t *testing.T) {
	groupsHome(t)
	catalog.Changed = nil
	for _, args := range [][]string{{"suffix", "own"}, {"suffix", "id"}, {"suffix", "first"}, {"suffix"}} {
		if err := modelCmd(args); err != nil {
			t.Fatal(args, err)
		}
	}
	if s := settings.Load(); provider.SuffixMode() != provider.SuffixFirst || !s.ProviderFirst || s.IDNames || !s.PlainOwnNames {
		t.Fatalf("first: %q %+v", provider.SuffixMode(), s)
	}
	if err := modelCmd([]string{"suffix", "on"}); err != nil || provider.SuffixMode() != provider.SuffixOn || settings.Load().ProviderFirst {
		t.Fatal(err, provider.SuffixMode())
	}
}

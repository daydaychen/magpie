package provider

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// CachedCards is the Usage page's cards as this magpie last read them,
// each with its kind: no vendor is asked, whatever their age. The cards
// are the page's with what was read of the same accounts and keys behind
// it since (cards_kept.go).
func CachedCards(now time.Time) []SubscriptionQuota {
	c := &subscriptionUsageCache
	c.Lock()
	data := c.data
	c.Unlock()
	kept := withAccountReadings(data)
	if data == nil {
		kept = keptCards() // agy-cli's and agy-tui's kept too (#9061)
	}
	subs := withDailyCredits(visibleQuotas(kept), now)
	p := &planQuotaCache
	p.Lock()
	plans := slices.Clone(p.data)
	p.Unlock()
	b := &keyBalanceCache
	b.Lock()
	balances := slices.Clone(b.data)
	b.Unlock()
	ps := keyCardProviders()
	if plans == nil || balances == nil {
		keptPlans, keptBalances := keptKeyCards(ps)
		if plans == nil {
			plans = keptPlans
		}
		if balances == nil {
			balances = keptBalances
		}
	}
	// named as each key is now first: a card read before a rename is
	// still its key's, which withKeyReadings finds by the name
	plans, balances = withKeyNames(plans), withKeyNames(balances)
	plans, balances = withKeyReadings(plans, ps, "plan"), withKeyReadings(balances, ps, "balance")
	plans, subs = seatCards(plans, subs)
	subs = WithImageLane(withAccountNames(subs), now)
	out := []SubscriptionQuota{}
	for _, g := range []struct {
		kind string
		qs   []SubscriptionQuota
	}{{"subscription", subs}, {"plan", plans}, {"balance", balances}} {
		for _, q := range g.qs {
			if q.From == "" {
				q.Kind = g.kind
				q.Via = catalog.ViaHere(nil)
				// a plugin's card actions are this computer's to press
				q.Actions = nil
				out = append(out, q)
			}
		}
	}
	return oneCardPerAccount(out)
}

// ReadAllCards has every card read again: the Usage page's Refresh.
func ReadAllCards(ctx context.Context) {
	AskEveryClaudeUsage()
	ForgetBalances()
	forgetPlanQuotas()
	Quotas(Asked(ctx))
}

// ForgetKeptCardsForTest has the cards kept on disk (quotas.json) read
// again from the home a test has set: they are read once per process.
func ForgetKeptCardsForTest() {
	c := &lastQuotas
	c.Lock()
	c.m, c.loaded = nil, false
	c.Unlock()
}

// cardAccountKey is what one account's copies share; "" for a card that
// is no account's (a key).
func cardAccountKey(q SubscriptionQuota) string {
	// a key's User is its name, which two keys may share
	if q.Provider == "" || q.Kind != "subscription" {
		return ""
	}
	leaf := q.Provider[strings.LastIndex(q.Provider, "/")+1:]
	if q.User != "" {
		return q.Kind + "\x00" + leaf + "\x00" + strings.ToLower(strings.TrimSpace(q.User))
	}
	// a key has no one's name: two keys of one name stay two cards
	return ""
}

func cardComplete(q SubscriptionQuota) bool {
	return q.Error == "" && (len(q.Windows) > 0 || q.Balance != "")
}

func cardReadAt(q SubscriptionQuota) time.Time {
	switch {
	case q.ReadAt != nil:
		return *q.ReadAt
	case q.AsOf != nil:
		return *q.AsOf
	case q.From == "":
		// this computer's own, with no time said, is just read
		return time.Now()
	}
	return time.Time{}
}

// newerCard says whether a is to be shown in place of b, copies of one
// account: a complete reading over an incomplete one, the later read,
// then the shorter way.
func newerCard(a, b SubscriptionQuota) bool {
	if ca, cb := cardComplete(a), cardComplete(b); ca != cb {
		return ca
	}
	if ta, tb := cardReadAt(a), cardReadAt(b); !ta.Equal(tb) {
		return ta.After(tb)
	}
	return len(a.Via) < len(b.Via)
}

// oneCardPerAccount is cards with one card of each account: the newest
// complete reading of its copies, in the place of the first copy.
func oneCardPerAccount(cards []SubscriptionQuota) []SubscriptionQuota {
	best := map[string]int{}
	drop := map[int]bool{}
	for i, q := range cards {
		k := cardAccountKey(q)
		if k == "" {
			continue
		}
		j, ok := best[k]
		if !ok {
			best[k] = i
			continue
		}
		if newerCard(q, cards[j]) {
			drop[j] = true
			best[k] = i
		} else {
			drop[i] = true
		}
	}
	if len(drop) == 0 {
		return cards
	}
	out := make([]SubscriptionQuota, 0, len(cards)-len(drop))
	for i, q := range cards {
		if !drop[i] {
			out = append(out, q)
		}
	}
	return out
}

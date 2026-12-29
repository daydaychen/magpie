package provider

// PLUGIN-SERVED (see AGENTS.md): Factory ("factory") is a retired built-in
// subscription, served by its plugin alone,
// @magpie-community/opencode-factory-auth (provider.BuiltinRetired). A key
// pasted here is checked with whoami and kept as the plugin's account.

// A Factory account added by its API key (fk-…), as droid takes one from
// FACTORY_API_KEY (#506): droid's om() hands the key on as the token, sent as
// "Authorization: Bearer fk-…" with the headers every request carries, and
// never renewed. droid's active org (st(), X-Factory-Org-Id) is what a
// sign-in stored, so a key alone sends none; whoami, asked with the key,
// says whose it is and where Factory serves its org, as droid's yP checks a
// key before it is used ("invalid-api-key" when whoami refuses it).

import (
	"github.com/yetone/magpie/internal/lazyre"
)

// factoryKeyPrefix is droid's Uh: what a Factory API key starts with.
const factoryKeyPrefix = "fk-"

var factoryKeyRe = lazyre.New(`\bfk-[A-Za-z0-9_\-]{8,}`)

// factoryKeyName is a key as it is shown before whoami names its account.
func factoryKeyName(k string) string {
	if len(k) <= 10 {
		return k
	}
	return k[:7] + "…" + k[len(k)-4:]
}

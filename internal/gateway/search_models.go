package gateway

import (
	"github.com/yetone/magpie/internal/provider"
)

// Web search as a provider's model list says it.
const (
	searchNative = "native"
	searchMagpie = "magpie"
)

// searchableModel is a model of p that magpie may search with: a Gemini
// on a Google sign-in, one of searchModels or a plugin marks that
// searches by itself (partSearcher), any other provider's.
func searchableModel(p provider.Provider, model string) bool {
	switch {
	case googleAccount(p), geminiKeySearches(p):
		return searchModel(model)
	case partSearcher(p):
		return searchesAlone(p, model)
	}
	return true
}

// webSearchOf is what this magpie's list tells of how it searches for e:
// magpie is whether it has a searcher. Native is every model this magpie
// would itself search with by the model alone (searchRank's searchers,
// each with its own models). A Claude subscription (Claude Code's
// WebSearch, as for this magpie's own searches) and a plugin's model it
// marks as one that searches were left at "magpie" (#7475); an AI Studio
// key's image models were said to search, which googleSearch doesn't do
// for them.
func webSearchOf(e provider.Entry, magpie bool) string {
	p := *e.Provider
	// one that acts only when asked (agy-cli) is never another magpie's
	// to pick by itself (searchRank)
	if e.Group == "" && !askedOnlySearcher(p) {
		if codeAssistSearches(p, provider.CodeAssist, e.Model) ||
			claudeAccount(p) || pluginSearches(p, e.Model) {
			return searchNative
		}
		for _, proto := range p.Speaks() {
			if proto == provider.Gemini && geminiKeySearches(p) {
				// googleSearch is Gemini's own (searchesFor): an image
				// model on the key searches for nothing
				if searchModel(e.Model) {
					return searchNative
				}
				continue
			}
			if searchesItself(p, proto) || modelSearches(p, proto, e.Model) {
				return searchNative
			}
		}
	}
	if magpie || searchesOwn(p) {
		return searchMagpie
	}
	return ""
}

// claudeAccount is a Claude subscription's sign-in, whose Claude Code runs
// a search offered to it with its own WebSearch (claudeCLIArgs): the
// searcher magpie picks first (searchRank).
func claudeAccount(p provider.Provider) bool {
	return p.Account != nil && p.Account.Agent == "claude"
}

package provider

// The retired built-in subscriptions: their sign-in, models, requests and
// usage belong to their community plugins. Their ids stay here for the
// plugin metadata, the keyed presets and the settings that name them.

import (
	"strings"
	"sync"
	"sync/atomic"
)

const (
	// agyCLIID is the agy-cli plugin's provider id.
	agyCLIID = "agy-cli"
	// agyCLIPackage is the agy-cli plugin's package.
	agyCLIPackage = "@magpie-community/opencode-agy-cli-auth"
	// WorkBuddyAIID is WorkBuddy AI's subscription, the international build's.
	WorkBuddyAIID = "workbuddy-ai"
	// QoderCNID is the Qoder CN subscription's id, the same as Qoder CN's agent.
	QoderCNID = "qoder-cn"
	// MiMoID is the MiMo subscription's id, as a provider and in logins.json.
	MiMoID = "mimo-app"
	// CommandCodePlanID is Command Code's subscription id, and its sign-in's.
	CommandCodePlanID = "commandcode-plan"
)

// qoderAgents are Qoder's two sites, two subscriptions.
var qoderAgents = []string{"qoder", QoderCNID}

// firstNonEmpty is the first of ss that isn't blank.
func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// wbSite is one WorkBuddy build: its id, name, website and API root, for
// the plugin's metadata.
type wbSite struct {
	id, name, website string
	endpoint          *string
}

// Where WorkBuddy's plan is; vars so tests can point them elsewhere.
var (
	wbEndpoint   = "https://copilot.tencent.com"
	wbAIEndpoint = "https://www.workbuddy.ai"
	wbCN         = &wbSite{id: "workbuddy", name: "WorkBuddy", website: "https://www.codebuddy.cn", endpoint: &wbEndpoint}
	wbAI         = &wbSite{id: WorkBuddyAIID, name: "WorkBuddy AI", website: "https://www.workbuddy.ai", endpoint: &wbAIEndpoint}
)

// api is the site's API root: auth and billing sit under it.
func (w *wbSite) api() string { return strings.TrimRight(*w.endpoint, "/") }

// wbSiteOf is the site of a subscription id, nil for neither.
func wbSiteOf(id string) *wbSite {
	switch id {
	case wbCN.id:
		return wbCN
	case wbAI.id:
		return wbAI
	}
	return nil
}

// WBRestrictedHint is what magpie adds to WorkBuddy's 403 code 11140.
const WBRestrictedHint = "WorkBuddy restricted this account for unusual activity; it stays out until WorkBuddy lifts that, which an appeal (Submit feedback in WorkBuddy) asks for"

// ZCodeRestrictedHint is what the ZCode plugin (0.1.27 on) adds to the
// ZCode API's 3012.
const ZCodeRestrictedHint = "ZCode's risk control blocked this account for unusual activity (code 3012); it rests, and the group's other providers are used. If the ZCode app fails on this account too, only ZCode support can lift the block"

// retiredBuiltins are the built-in subscriptions whose code is gone: their
// plugins serve them.
var retiredBuiltins = map[string]bool{
	"zed":             true,
	"kiro":            true,
	"cursor":          true,
	"qoder":           true,
	QoderCNID:         true,
	"workbuddy":       true,
	WorkBuddyAIID:     true,
	MiMoID:            true,
	"zcode":           true,
	"factory":         true,
	"grok":            true,
	"devin":           true,
	CommandCodePlanID: true,
	"antigravity":     true,
}

// BuiltinRetired is whether magpie's built-in id is retired: its plugin
// serves it, and the built-in serves nothing.
func BuiltinRetired(id string) bool {
	if id == "antigravity" && antigravityBuiltinForTest.Load() > 0 {
		return false
	}
	return retiredBuiltins[id]
}

// antigravityBuiltinForTest counts the tests that serve the built-in
// Antigravity again (AntigravityBuiltinForTest).
var antigravityBuiltinForTest atomic.Int32

// AntigravityBuiltinForTest serves the built-in Antigravity again until the
// returned func runs. Its route has served nothing since it was retired on
// 11-15, and its code is still shared with Gemini CLI's: the tests of that
// route use this until the code is taken out (#6723).
func AntigravityBuiltinForTest() func() {
	antigravityBuiltinForTest.Add(1)
	var once sync.Once
	return func() { once.Do(func() { antigravityBuiltinForTest.Add(-1) }) }
}

// PluginServes is whether the built-in id's subscription is its plugin's to
// serve, and magpie's built-in code serves none of it.
func PluginServes(id string) bool { return BuiltinRetired(id) }

// The built-in subscriptions are no longer moved onto plugins by magpie:
// these answer nothing.

func OnPlugins() []string       { return nil }
func MovedOnto(string) []string { return nil }
func MovableIDs() []string      { return nil }

// AgyCLIID is the agy-cli plugin's provider id.
const AgyCLIID = agyCLIID

// AgyHasEvery says whether Antigravity (local agy CLI) holds every account
// the withdrawn Antigravity plugin had: there is no move any more.
func AgyHasEvery() bool { return false }

// AgyCLIPackage is the agy-cli plugin's package.
const AgyCLIPackage = agyCLIPackage

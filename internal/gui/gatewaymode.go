package gui

import (
	"sync/atomic"

	"github.com/yetone/magpie/internal/sessions"
)

// webPage is set once the page is served by `magpie web`.
var webPage atomic.Bool

// gatewayMode is whether the page is in gateway mode, and why. This fork
// is the gateway alone, so its pages are the gateway's.
func gatewayMode(bool) (bool, string) { return false, "" }

// ownSessionsOff keeps magpie from reading this computer's agents' own
// session files (sessions.OwnOff): this fork has no agents, so only what
// came through the gateway shows.
func ownSessionsOff() bool { return true }

func init() {
	f := ownSessionsOff
	sessions.OwnOff.Store(&f)
}

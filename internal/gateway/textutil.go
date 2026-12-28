package gateway

import (
	"crypto/rand"
	"strings"
)

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func newMCPSession() string { return "magpie-" + rand.Text() }

// HubModelMeta and HubSessionMeta are _meta keys a tool call carries.
const (
	HubModelMeta   = "magpie/model"
	HubSessionMeta = "magpie/session"
)

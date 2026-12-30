package gateway

import (
	"crypto/rand"
	"strings"
)

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func newMCPSession() string { return "magpie-" + rand.Text() }

// HubModelMeta is the _meta key a tool call carries for the model that
// asked for it.
const HubModelMeta = "magpie/model"

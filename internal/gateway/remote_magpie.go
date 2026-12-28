package gateway

import (
	"context"
	"net/http"
	"os"
	"strings"

)

// caller is who a request is recorded as: its agent, and the session it
// named. session and native are the session the caller named
// (sessionOf's X-Magpie-Session, and the agent's own header
// nativeSessionOf takes, by its name). via is kept for records made by an
// older magpie and is always "" here.
type caller struct {
	agent, via string
	session    string
	native     [2]string // header, value
	// compact is DSH's compaction mark as it came, passed on with the
	// session so the call is recorded as one (#2505)
	compact string
	// ua is the User-Agent the request came with, as it came: the one a
	// provider that passes the agent's on is sent (userAgentFor).
	ua string
	// claudeHere is that the request is Claude Code's on this computer
	// (claudeTTLOf)
	claudeHere bool
}

type callerCtx struct{}

// withCaller notes on each request who it is recorded as.
func withCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), callerCtx{}, callerFrom(r))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// callerFrom reads who r is recorded as: the one rule for every place that
// names a request's agent (usage, sessions, the routing trace, the masking
// log, the requests in flight).
func callerFrom(r *http.Request) caller {
	c := caller{agent: agentOf(r), session: boundedSession(r.Header.Get(SessionHeader)), ua: r.Header.Get("User-Agent")}
	if dshCompacts(r.Header) {
		c.compact = boundedSession(r.Header.Get(dshCompactHeader))
	}
	for _, h := range sessionHeaders {
		if v := boundedSession(sessionIn(r.Header, h)); v != "" {
			c.native = [2]string{h, v}
			break
		}
	}
	// Claude Code, known by its token or its User-Agent; Claude Desktop's
	// keeps a settings.json of its own
	c.claudeHere = (c.agent == "claude" || fromClaudeCode(r.Header)) && c.agent != "claude-desktop" && local(r)
	return c
}

// claudeTTLOf is how long the prompt cache of c's request is to be kept,
// as the user of this computer picked it: "5m", "1h", "default" for no
// pick, "" when unknown (not Claude Code's, or its settings.json
// unreadable).
func claudeTTLOf(c caller) string {
	if c.agent == "claude-desktop" {
		// Claude Desktop reaches magpie with a gateway key, which Claude
		// Code takes for an API key and marks five minutes with no ttl
		// (its docs: automatic is 1 hour on a subscription, 5 minutes on an
		// API key), though magpie's run is on a subscription. Its marks
		// can't say a pick, so none is read from them: the run keeps
		// Claude Code's own default (DIYgod on X)
		return "default"
	}
	if !c.claudeHere {
		return ""
	}
	if !claudeSettingsKnown() {
		return ""
	}
	if ttl := claudePickedTTL(os.Environ()); ttl != "" {
		return ttl
	}
	return "default"
}

// callerOf is who the request is recorded as.
func callerOf(r *http.Request) caller {
	if c, ok := r.Context().Value(callerCtx{}).(caller); ok {
		return c
	}
	return caller{agent: agentOf(r)}
}

// ruleAgentOf is the agent a group's rules (pause, send-to, agents=)
// match r by: the agent that sent it (agentOf).
func ruleAgentOf(r *http.Request) string { return agentOf(r) }

// boundedSession is a session header's value as magpie keeps it: trimmed,
// at most 128 bytes, as sessionOf takes it.
func boundedSession(v string) string {
	v = strings.TrimSpace(v)
	return v[:min(len(v), 128)]
}

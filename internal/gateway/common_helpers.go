package gateway

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
)

// claudeProxy is the proxy a Claude Code request or run goes through: the
// request's own choice, else the Claude subscription's.
func claudeProxy(ctx context.Context) string {
	if c := netproxy.Choice(ctx); c != "" {
		return c
	}
	return provider.ProxyOf("claude")
}

// cacheMark1h is an hour's prompt-cache mark.
func cacheMark1h() map[string]string {
	return map[string]string{"type": "ephemeral", "ttl": "1h"}
}

// withImages says m has an image of its own, not in a tool result.
func withImages(m Message) bool {
	return slicesContainsImage(m.Parts)
}

func slicesContainsImage(parts []Part) bool {
	for _, p := range parts {
		if p.Kind == Image {
			return true
		}
	}
	return false
}

// billingHeader is Claude Code's billing line with its fields, which the
// block after follows with no newline between.
var billingHeader = lazyre.New(`^x-anthropic-billing-header:(\s*[A-Za-z_]+=[^;\s]*;)*\s*`)

// withoutBillingHeader is system without Claude Code's billing line at
// its start.
func withoutBillingHeader(system string) string {
	return billingHeader.ReplaceAllString(system, "")
}

// claudeConfigDir is Claude Code's config folder (~/.claude).
func claudeConfigDir() string { return appdir.ClaudeDir() }

// claudePickedTTL is the user's pick claudeRunTTL reads, "" for none.
func claudePickedTTL(env []string) string {
	settingsPath := filepath.Join(claudeConfigDir(), "settings.json")
	envOf := func(k string) string {
		if v, _ := edit.GetJSON(settingsPath, "env."+k); v != "" {
			return v
		}
		for _, e := range env {
			if v, found := strings.CutPrefix(e, k+"="); found {
				return v
			}
		}
		return ""
	}
	if forced(envOf("FORCE_PROMPT_CACHING_5M")) {
		return "5m"
	}
	if v := envOf("CLAUDE_CODE_PROMPT_CACHE_TTL"); v == "5m" || v == "1h" {
		return v
	}
	if v, _ := edit.GetJSON(settingsPath, "promptCacheTtl"); v == "5m" || v == "1h" {
		return v
	}
	return ""
}

// claudeSettingsKnown: Claude Code's settings.json here is missing or
// reads and parses, so claudePickedTTL is the pick; a file that can't be
// read says nothing of one.
func claudeSettingsKnown() bool {
	b, err := edit.Read(filepath.Join(claudeConfigDir(), "settings.json"))
	return err == nil && (len(strings.TrimSpace(string(b))) == 0 || edit.ValidJSONC(b))
}

// claudeTUIOn is false: this fork serves no Claude subscription bridge.
func claudeTUIOn() bool { return false }

// claudeTUIErrLead begins errors of the removed interactive bridge mode;
// kept for the refusal words matching.
const claudeTUIErrLead = "Claude Code's interactive mode, on in Settings"

// logSafe is s as one line for a log: secrets out, this user's home
// folder and any other written ~, long ones cut.
func logSafe(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = homeSafe(s)
	s = redact.Scrub(s)
	const head, tail = 300, 500
	if len(s) > head+tail {
		i := head
		for i > 0 && !utf8.RuneStart(s[i]) {
			i--
		}
		s = s[:i] + " " + clipTail(s, tail)
	}
	return s
}

// homeSafe writes ~ for this user's home folder in s, in each of its
// spellings, and for any other home folder (homePath).
func homeSafe(s string) string {
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		for _, h := range []string{home, filepath.ToSlash(home), strings.ReplaceAll(home, "/", `\`)} {
			s = strings.ReplaceAll(s, h, "~")
		}
	}
	return homePath.ReplaceAllString(s, "~")
}

// clipTail is the last n bytes of s, from a rune boundary, with an ellipsis.
func clipTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return "…" + s[i:]
}

// carryUpdate keeps this message's known 1h writes when a partial split
// left them out.
func (u Usage) carryUpdate(this, before Usage) Usage {
	if u.CacheWrite1h == 0 && u.cacheCreationHasCounts {
		u.CacheWrite1h = this.CacheWrite1h
	}
	return u.after(before, true)
}

// after is u, the usage of the request answering now, as told the
// client of a reply that earlier requests began (before): another try,
// the message after Claude Code's own tool call, a search round. Their
// output and reasoning are added to this one's; their prompt is billed
// as the reply's Deferred. update is whether u only updates what the
// client was told, so only the counts it has are added to.
func (u Usage) after(before Usage, update bool) Usage {
	b := before.billed()
	u = u.plus(Usage{Output: b.Output, Reasoning: b.Reasoning}, update)
	if b.Input+b.CacheRead+b.CacheWrite+b.CacheWrite1h == 0 {
		return u
	}
	d := Usage{Input: b.Input, CacheRead: b.CacheRead, CacheWrite: b.CacheWrite, CacheWrite1h: b.CacheWrite1h}
	if own := u.Deferred; own != nil {
		d.Input += own.Input
		d.Output += own.Output
		d.CacheRead += own.CacheRead
		d.CacheWrite += own.CacheWrite
		d.CacheWrite1h += own.CacheWrite1h
		d.Reasoning += own.Reasoning
	}
	u.Deferred = &d
	return u
}

// plus adds v's counts to u's; only to those u has, when it only updates
// what the client was told.
func (u Usage) plus(v Usage, only bool) Usage {
	if only && u.CacheWrite > 0 && !u.cacheCreationHasCounts && u.CacheWrite1h == 0 {
		u.cacheCreationReported = false
	}
	for _, f := range []struct{ a, b *int }{{&u.Input, &v.Input}, {&u.Output, &v.Output}, {&u.CacheRead, &v.CacheRead}, {&u.Reasoning, &v.Reasoning}} {
		if *f.a > 0 || !only {
			*f.a += *f.b
		}
	}
	writes := u.CacheWrite > 0
	if writes || !only {
		u.CacheWrite += v.CacheWrite
	}
	if u.CacheWrite1h > 0 || u.cacheCreationHasCounts || !only {
		u.CacheWrite1h += v.CacheWrite1h
	}
	if !only {
		u.cacheCreationReported = u.cacheCreationReported || v.cacheCreationReported
	}
	return u
}

// memGOOS and memRoot are the system memLimit reads, and the root its
// files are under, for tests.
var (
	memGOOS = runtime.GOOS
	memRoot = "/"
)

// memOwn says memLimit reads this computer, so where it reads nothing
// the computer's memory may stand in.
func memOwn() bool { return memGOOS == runtime.GOOS && memRoot == "/" }

// memLimit is the memory magpie's processes may use (proc.MemLimitAt).
func memLimit(goos, root string) (int64, string) { return proc.MemLimitAt(goos, root) }

// forced says v is a true env value.
func forced(v string) bool { return v != "" && v != "0" && v != "false" }

// homePath is a user's home folder in a path, on Windows, a Mac or Linux.
var homePath = lazyre.New(`(?i)(?:\b[a-z]:)?[\\/]+(?:users|home)[\\/]+[^\\/\s"'│:]+`)

var _ = fmt.Sprintf

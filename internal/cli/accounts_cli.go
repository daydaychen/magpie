package cli

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// accountsCmd: `magpie accounts [agent] [--json]`, `magpie accounts add <agent>`,
// `magpie accounts switch|forget <agent> <email>`, `magpie accounts switch <claude|codex> next`,
// `magpie accounts project <gemini|antigravity> <email> <project>`,
// `magpie accounts alias <agent> <email> [<name>|--clear]`
// `magpie accounts switch-only <codex|claude|agy-cli> [on|off]`
// `magpie accounts auto-switch agy-cli [on|off]`
// `magpie accounts signin <workbuddy|workbuddy-ai> [switch|forget <name>]`
// — the subscriptions magpie remembers, how much of each one's allowance is
// used, and switching the agent between them.
func accountsCmd(args []string) error {
	const usage = "usage: magpie accounts [claude|codex|grok|copilot|gemini|antigravity|zed|factory|mimo|<plugin>] [--json] | magpie accounts add <claude|codex|gemini|antigravity|zed|factory|mimo|<plugin>> | magpie accounts add copilot [--host <name>.ghe.com] | magpie accounts access-only codex <email> [on|off] | magpie accounts refresh [--json] | magpie accounts checkin [--json] | magpie accounts project <gemini|antigravity> <email> <gcp-project-id> | magpie accounts alias <agent|<plugin>> <email> [<name>|--clear]"
	agentID := func(s string) (string, error) {
		switch strings.ToLower(s) {
		case "claude", "cc":
			return "claude", nil
		case "codex":
			return "codex", nil
		case "gemini", "gemini-cli":
			return "gemini", nil
		case "antigravity", "ag":
			return "antigravity", nil
		case "zed":
			return "zed", nil
		case "factory", "droid":
			return "factory", nil
		case "mimo", "mimo-app", "xiaomi-mimo":
			return provider.MiMoID, nil
		case "copilot":
			return "copilot", nil
		}
		// a plugin's subscription, by its provider's id or name, as a built-in's
		if pp, err := pluginProvider(context.Background(), s); err == nil {
			return provider.PluginID(pp.ID), nil
		}
		return "", fmt.Errorf("%q: only Claude Code, ChatGPT (codex), Copilot, Gemini CLI, Antigravity, Zed, Factory, Xiaomi MiMo and plugins' accounts can be added and switched\n%s", s, usage)
	}
	if len(args) > 1 && args[1] == "project" {
		if len(args) != 5 {
			return fmt.Errorf("%s", usage)
		}
		if err := notFlag(args[4], "a project id"); err != nil {
			return err
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		if err := provider.SetGoogleProject(id, args[3], args[4]); err != nil {
			return err
		}
		if strings.TrimSpace(args[4]) == "" {
			fmt.Println(green.Render("✓"), args[3], "no longer names a Google Cloud project")
		} else {
			fmt.Println(green.Render("✓"), args[3], "now uses Google Cloud project", args[4])
		}
		return nil
	}
	if len(args) > 1 && args[1] == "alias" {
		// a name of the user's own for an account (#1515): magpie's,
		// never written to the vendor's or plugin's sign-in
		if len(args) < 4 {
			return fmt.Errorf("%s", usage)
		}
		if !(len(args) == 5 && args[4] == "--clear") {
			for _, w := range args[4:] {
				if err := notFlag(w, "a name"); err != nil {
					return err
				}
			}
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		user, err := accountNamed(id, args[3])
		if err != nil {
			return err
		}
		name := strings.Join(args[4:], " ")
		if name == "--clear" {
			name = ""
		}
		if len(args) == 4 {
			// no name: say what it is
			if a := provider.AccountNameOf(id, user); a != "" {
				fmt.Println(a)
			} else if s := provider.SeatNameOf(id, user); s != "" {
				fmt.Println(s, muted.Render("· the key plan this account stands in for; name it: magpie accounts alias "+args[2]+" "+args[3]+" <name>"))
			} else {
				fmt.Println(muted.Render(user + " has no name of its own · name it: magpie accounts alias " + args[2] + " " + args[3] + " <name>"))
			}
			return nil
		}
		if err := provider.SetAccountName(id, user, name); err != nil {
			return err
		}
		if name = provider.AccountNameOf(id, user); name == "" {
			fmt.Println(green.Render("✓"), user, "no longer has a name of its own")
		} else {
			fmt.Println(green.Render("✓"), user, "is now named", name)
		}
		return nil
	}
	if len(args) > 1 && args[1] == "access-only" {
		return accessOnlyCmd(args[2:])
	}
	if len(args) > 1 && args[1] == "refresh" {
		return refreshAccounts(len(args) > 2 && args[2] == "--json")
	}
	if len(args) > 1 && args[1] == "checkin" {
		return checkinWorkBuddy(len(args) > 2 && args[2] == "--json")
	}
	if len(args) > 1 && args[1] == "add" {
		// a Copilot account by GitHub's device code, on github.com or an
		// enterprise's <name>.ghe.com (#723)
		if len(args) >= 3 && strings.EqualFold(args[2], "copilot") {
			var host string
			switch {
			case len(args) == 5 && args[3] == "--host":
				host = args[4]
			case len(args) == 4 && strings.HasPrefix(args[3], "--host="):
				host = strings.TrimPrefix(args[3], "--host=")
			case len(args) != 3:
				return fmt.Errorf("usage: magpie accounts add copilot [--host <name>.ghe.com]")
			}
			h, err := provider.CopilotHost(host)
			if err != nil {
				return err
			}
			if h != "" {
				return addAccount("copilot:" + h)
			}
			return addAccount("copilot")
		}
		if len(args) != 3 {
			return fmt.Errorf("%s", usage)
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		return addAccount(id)
	}
	if len(args) > 1 && args[1] == "forget" {
		// a Copilot account's host, for a login on more than one (#1220)
		host, hasHost := "", false
		for i := 2; i < len(args); i++ {
			if v, ok := strings.CutPrefix(args[i], "--host="); ok {
				host, hasHost = v, true
				args = slices.Delete(slices.Clone(args), i, i+1)
				break
			}
			if args[i] == "--host" && i+1 < len(args) {
				host, hasHost = args[i+1], true
				args = slices.Delete(slices.Clone(args), i, i+2)
				break
			}
		}
		if len(args) != 4 {
			return fmt.Errorf("%s", usage)
		}
		id, err := agentID(args[2])
		if err != nil {
			return err
		}
		if hasHost {
			if id != "copilot" {
				return fmt.Errorf("--host names a Copilot account's host\n%s", usage)
			}
			h, err := provider.CopilotHost(host)
			if err != nil {
				return err
			}
			login, _, _ := strings.Cut(args[3], "@")
			args[3] = provider.CopilotAccountName(login, h)
		}
		user, err := accountNamed(id, args[3])
		if err != nil {
			return err
		}
		who := shownAccount(id, user) // by the name the user gave it
		if err := provider.ForgetLogin(id, user); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "forgot", who)
		return nil
	}
	which, asJSON := "", false
	for _, a := range args[1:] {
		switch strings.ToLower(a) {
		case "--json":
			asJSON = true
		case "grok", "copilot":
			which = strings.ToLower(a)
		default:
			id, err := agentID(a)
			if err != nil {
				return err
			}
			which = id
		}
	}
	ls := provider.Logins(which)
	rows := accountRows(ls, time.Now())
	agyLine := agySignInLine(which, rows)
	if asJSON {
		b, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	if len(ls) == 0 {
		if agyLine != "" {
			fmt.Println(agyLine)
		}
		fmt.Println(muted.Render("no accounts yet ·"), "add one: magpie accounts add <claude|codex|gemini|antigravity>")
		return nil
	}
	// an account named by the user, or for the key plan it stands in
	// for, by that name first (#1515)
	who := func(r accountRow) string {
		if r.Alias != "" {
			return r.Alias + " · " + r.User
		}
		return r.User
	}
	width := 0
	for _, r := range rows {
		width = max(width, lipgloss.Width(who(r)))
	}
	now := time.Now() // one instant for every window's reset time
	for _, r := range rows {
		mark := "  "
		switch {
		case r.Active:
			mark = green.Render("● ")
		case r.On:
			mark = muted.Render("○ ")
		}
		plan := ""
		if r.Plan != "" {
			plan = " · " + r.Plan
		}
		line := fmt.Sprintf("%s%-7s %s %s", mark, r.Agent, pad(who(r), width), muted.Render(fmt.Sprintf("%-8s", plan)))
		for _, w := range r.Windows {
			line += "  " + quotaCell(w, now)
		}
		if r.Balance != "" {
			line += "  " + balanceCell(r.Balance, r.Agent, r.User)
		}
		if r.Resets != nil {
			line += "  " + resetsCell(r.Resets, r.Agent, r.User)
		}
		if r.Lapsed != "" {
			line += "  " + muted.Render(r.Lapsed)
		} else if r.Error != "" {
			line += "  " + muted.Render(r.Error)
		}
		line += quotaReadingCell(r.AsOf, r.ReadAt, r.Windows)
		fmt.Println(line)
	}
	if agyLine != "" {
		fmt.Println(agyLine)
	}
	fmt.Println(faint.Render("  ● signed in · ○ takes over when it runs out · add one: magpie accounts add <agent>"))
	return nil
}

// agySignInLine is, for Antigravity's and agy-cli's accounts, the account
// agy and the Antigravity app are really signed in to (agyOn), and rows
// marked as it: magpie's list says only what magpie last did, and agy can
// have been signed in to another account since, outside magpie (#1762).
// The retired built-in's list serves nothing, so none of it is marked
// signed in. "" when there is nothing to say: Only switch agy's sign-in
// off, or the list's first is the one agy is on.
func agySignInLine(which string, rows []accountRow) string {
	agy := provider.PluginID(provider.AgyCLIID)
	retired := false
	if which == "antigravity" {
		id, err := provider.AntigravitySwitchesAs()
		retired = err != nil || id != "antigravity"
	}
	if which != agy && !retired {
		return ""
	}
	on, where, err := agyOn()
	if err != nil {
		return "  " + muted.Render(fmt.Sprintf("magpie couldn't read which account agy is signed in to (%s: %v)", where, err))
	}
	first := ""
	for i := range rows {
		email, _, _ := strings.Cut(rows[i].User, " · ")
		if rows[i].Active && first == "" {
			first = rows[i].User
		}
		if on != "" && which == agy {
			rows[i].Active = strings.EqualFold(strings.TrimSpace(email), on)
		} else if retired {
			rows[i].Active = false
		}
	}
	switch {
	case on == "":
		return ""
	case which == agy && first != "" && !strings.EqualFold(first, on):
		return "  " + bold.Render("!") + fmt.Sprintf(" agy and the Antigravity app are signed in to %s (%s), not %s: signed in outside magpie", shownAccount(agy, on), where, shownAccount(agy, first))
	case which == agy:
		return ""
	}
	return "  " + muted.Render(fmt.Sprintf("agy and the Antigravity app are signed in to %s (%s) · switch it: magpie accounts switch agy-cli <email>", shownAccount(agy, on), where))
}

// antigravitySwitched is the subscription `magpie accounts switch
// antigravity` switches (provider.AntigravitySwitchesAs): agy-cli's once
// the built-in is retired, whose list nothing reads (#1762), said so, so
// that an account is looked for, and refused, among agy-cli's.
func antigravitySwitched() (string, error) {
	id, err := provider.AntigravitySwitchesAs()
	if err != nil || id == "antigravity" {
		return id, err
	}
	fmt.Println(muted.Render("Antigravity's accounts are agy-cli's: switching agy's sign-in (magpie accounts switch agy-cli <email>)"))
	return id, nil
}

// agyOn is provider.AgyOn; tests stand in for agy's keyring.
var agyOn = provider.AgyOn

// accountRow is one account and its allowance, as `magpie accounts` shows it.
type accountRow struct {
	Agent   string      `json:"agent"`
	User    string      `json:"user"`
	Plan    string      `json:"plan,omitempty"`
	Active  bool        `json:"active"` // the agent is signed in to it
	On      bool        `json:"on"`     // in use: the active one, or next in line
	Windows []quotaSpan `json:"windows"`
	Error   string      `json:"error,omitempty"`
	Lapsed  string      `json:"lapsed,omitempty"` // its sign-in has to be made again
	AsOf    *time.Time  `json:"asOf,omitempty"`   // last reading when it couldn't be read now
	ReadAt  *time.Time  `json:"readAt,omitempty"` // when what is shown was read, when known
	// Resets are a Codex account's rate-limit resets, when it holds any.
	Resets *provider.ResetCredits `json:"resets,omitempty"`
	// Balance is what the account holds beside its windows, a ChatGPT
	// account's credits, when the vendor tells it.
	Balance string `json:"balance,omitempty"`
	// Alias is the account's name of the user's own, else Seat: the name
	// of the key plan whose card this account's stands in for (#1515).
	Alias string `json:"alias,omitempty"`
	Seat  string `json:"seat,omitempty"`
}

type quotaSpan = provider.QuotaSpan

// accountRows asks each agent's accounts for their allowance at once; what
// was asked less than a minute ago comes from magpie's cache.
func accountRows(ls []provider.Login, now time.Time) []accountRow {
	// the user asking, read even when allowances are read only when asked
	ctx, cancel := context.WithTimeout(provider.Asked(context.Background()), 15*time.Second)
	defer cancel()
	usage := map[string]map[string]provider.SubscriptionQuota{}
	seen := map[string]bool{}
	provider.AskClaudeUsage()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, l := range ls {
		if seen[l.Agent] {
			continue
		}
		seen[l.Agent] = true
		wg.Add(1)
		go func(agent string) {
			defer wg.Done()
			u := provider.LoginUsageShown(ctx, agent)
			mu.Lock()
			usage[agent] = u
			mu.Unlock()
		}(l.Agent)
	}
	wg.Wait()
	rows := []accountRow{}
	for _, l := range ls {
		r := accountRow{Agent: l.Agent, User: l.User, Plan: l.Plan, Active: l.Active, On: l.On, Windows: []quotaSpan{}, Lapsed: l.Lapsed}
		r.Seat = provider.SeatNameOf(l.Agent, l.User)
		r.Alias = provider.AccountAlias(l.Agent, l.User, r.Seat)
		read := false
		for user, q := range usage[l.Agent] {
			if !strings.EqualFold(user, l.User) {
				continue
			}
			read = true
			// a Claude or Codex account's plan as its reading says, as the
			// GUI names it: Codex's sign-in says the plan it was signed in
			// on, not one upgraded since (CoderMaurice on X); a ChatGPT API
			// account's reading is its Codex twin's, the plan's now too
			// (tmr11235 on X)
			if r.Plan == "" || q.Plan != "" && q.Error == "" && (l.Agent == "claude" || l.Agent == "codex" || l.Agent == provider.ChatGPTAPIID) {
				r.Plan = cmp.Or(q.Plan, r.Plan)
			}
			r.Error, r.Resets, r.AsOf, r.ReadAt, r.Balance = q.Error, q.Resets, q.AsOf, q.ReadAt, q.Balance
			if provider.UsageNotAsked(q) || q.Error == provider.ErrUsageNotOn {
				// agy-cli's or agy-tui's, read when asked: how to ask (agy_asked.go)
				r.Error = provider.UsageUnread(l.Agent)
			}
			// a pool's own windows stand in for the models' drawing on it,
			// as the usage page shows them
			for _, w := range provider.PooledWindows(q.Windows) {
				s := quotaSpan{Name: w.Name, Used: w.Used, Remaining: max(0, 100-w.Used), ResetsAt: w.ResetsAt, NotReadSince: w.NotReadSince, Display: w.Display, Text: w.Text, Pool: w.Pool, Unit: w.Unit, Balance: w.Balance}
				if s.ResetsAt == nil && w.ResetSecs > 0 {
					t := now.Add(time.Duration(w.ResetSecs) * time.Second)
					s.ResetsAt = &t
				}
				r.Windows = append(r.Windows, s)
			}
		}
		if !read {
			// no reading, as no one is asked for: say why (#1762)
			r.Error = provider.UsageUnread(l.Agent)
		}
		rows = append(rows, r)
	}
	return rows
}

// quotaCell is one window in a line as of now: "5h 42% ↻2h13m 14:13".
func quotaCell(w quotaSpan, now time.Time) string {
	name := strings.NewReplacer(" hours", "h", " hour", "h", " days", "d", " day", "d", " · ", " ").Replace(w.Name)
	if w.Unlimited {
		// no cap is not 0% of one: a remote magpie's gateway key held to
		// no limit (#1547) read "Limit 0%"
		return name + " unlimited"
	}
	if w.NotReadSince != nil {
		// started again since the reading kept for it: unknown, not 0%
		// (plugins#1923)
		return name + " " + muted.Render("reset "+w.NotReadSince.Local().Format("Jan 2 15:04")+", not read since")
	}
	cell := fmt.Sprintf("%s %.0f%%", name, w.Used)
	if w.Balance != nil {
		// a wallet tells what is left, never a share (#3950)
		cell = name + " " + provider.BalanceText(*w.Balance, w.Unit)
	} else if w.Text {
		// a row of text alone has no share to tell
		cell = name + " " + w.Display
	} else if c := (provider.QuotaWindow{Display: w.Display, Amount: w.Amount, Limit: w.Limit, Unit: w.Unit}).Count(false); c != "" {
		// the window's own count, as the card says it: a ChatGPT seat's
		// spend limit "12.34 / 100 USD" (#8431)
		cell += " (" + c + ")"
	}
	if w.ResetsAt != nil {
		if !w.ResetsAt.After(now) {
			cell += muted.Render(" · reset time passed " + w.ResetsAt.Local().Format("Jan 2 15:04"))
		} else {
			cell += muted.Render(" ↻" + untilShort(w.ResetsAt.Sub(now)) + " " + provider.ResetClock(*w.ResetsAt, now))
		}
	}
	return cell
}

// quotaReadingCell says when a line was read: "as of … (cached)" for a
// reading kept in place of one that failed, "read 12m ago" for one a
// cache handed back (a Claude account's waits for Claude Code to tell it
// again), nothing for one just read.
func quotaReadingCell(at, readAt *time.Time, ws []quotaSpan) string {
	if at == nil {
		if readAt != nil && time.Since(*readAt) >= 2*time.Minute {
			return "  " + muted.Render("read "+ago(*readAt))
		}
		return ""
	}
	cell := "  " + muted.Render("as of "+at.Local().Format("Jan 2 15:04")+" (cached)")
	if slices.ContainsFunc(ws, func(w quotaSpan) bool {
		return w.NotReadSince != nil || w.ResetsAt != nil && !w.ResetsAt.After(time.Now())
	}) {
		cell += muted.Render(" · expired window; current allowance unknown")
	}
	return cell
}

// untilShort is a time left as "45m", "2h13m" or "3d4h".
func untilShort(d time.Duration) string {
	switch {
	case d <= 0:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
}

// signInRisks are what is said before a sign-in to a subscription whose
// vendor may suspend an account used from another agent, as the window's
// risk step says it.
var signInRisks = map[string]string{"antigravity": provider.AntigravityRisk, "agy-cli": provider.AntigravityRisk,
	"claude": provider.ClaudeRisk, "workbuddy": provider.WorkBuddyRisk, "workbuddy-ai": provider.WorkBuddyRisk}

// askRisk says id's risk, if it has one, and asks before signing in.
func askRisk(id string) error {
	risk := signInRisks[id]
	if risk == "" {
		return nil
	}
	fmt.Println(bold.Render("!"), risk)
	fmt.Print("Sign in anyway? [y/N] ")
	var yes string
	fmt.Scanln(&yes)
	if !strings.EqualFold(strings.TrimSpace(yes), "y") && !strings.EqualFold(strings.TrimSpace(yes), "yes") {
		return fmt.Errorf("sign-in canceled")
	}
	return nil
}

// agyCLI adds agy-cli's plugin and signs in to it; tests stand in for it.
var agyCLI = struct {
	installed func() bool
	add       func(ctx context.Context) error
	login     func(ctx context.Context, id, method string) error
}{
	installed: func() bool {
		for _, e := range plugin.Load().Plugins {
			if plugin.Name(e.Spec) == provider.AgyCLIPackage {
				return true
			}
		}
		return false
	},
	add: func(ctx context.Context) error {
		if !plugin.HasBun() {
			fmt.Println(muted.Render("Downloading Bun " + plugin.BunInUse() + ", which plugins run on…"))
		}
		if _, err := provider.AddPlugin(ctx, provider.AgyCLIPackage); err != nil {
			return err
		}
		provider.HandOver(ctx, false)
		return nil
	},
	login: pluginLogin,
}

// addAntigravity signs in to Antigravity through agy-cli's plugin, the one
// that serves it now that the built-in and the plugin before agy-cli are
// withdrawn, adding the plugin first when it isn't here (#7828: the
// account card sent a personal Google account here, and the sign-in looked
// for a plugin of the old id).
func addAntigravity(ctx context.Context) error {
	if !agyCLI.installed() {
		fmt.Println(muted.Render("Adding " + provider.AgyCLIPackage + ", which Antigravity is signed in to through…"))
		if err := agyCLI.add(ctx); err != nil {
			return fmt.Errorf("adding %s: %w", provider.AgyCLIPackage, err)
		}
	}
	return agyCLI.login(ctx, provider.AgyCLIID, "")
}

// addAccount signs in to one more subscription in the browser, the way the
// window's "Add account" does.
func addAccount(agentID string) error {
	if err := askRisk(agentID); err != nil {
		return err
	}
	if agentID == "antigravity" {
		return addAntigravity(context.Background())
	}
	if _, plug := provider.PluginOf(agentID); plug || provider.PluginServes(agentID) {
		return pluginLogin(context.Background(), agentID, "")
	}
	st, err := provider.StartSignIn(agentID)
	if err != nil {
		return err
	}
	if st.State == "installing" {
		fmt.Printf("Installing %s, which %s is used through…\n", st.Installing, agentID)
		for st.State == "installing" {
			time.Sleep(500 * time.Millisecond)
			st, _ = provider.SignInStatus(st.ID)
		}
		if st.State != "waiting" {
			return fmt.Errorf("sign-in didn't finish: %s", st.Error)
		}
	}
	linkOnly := settings.Shared().SignInLinkOnly
	if linkOnly {
		// the user keeps sign-in pages to a browser of their own
		fmt.Println("Open this link in the browser you sign in with:")
	} else {
		fmt.Println("Finish signing in in your browser. If it didn't open, go to:")
	}
	fmt.Println(faint.Render(st.URL))
	if st.Code != "" {
		fmt.Println("and confirm the code", st.Code)
	}
	if !linkOnly {
		openInBrowser(st.URL)
	}
	ctx, stop := interruptContext()
	defer stop()
	if st.PasteCallback || st.PasteCode {
		switch {
		case st.PasteCode:
			fmt.Println("Paste the code the page shows here and press Enter:")
		case st.CallbackBlocked == "reserved":
			// the port ChatGPT comes back to can't be had (#1782)
			fmt.Println(amber.Render("!"), fmt.Sprintf("Windows keeps port %d, where the sign-in comes back, for Hyper-V, WSL or Docker, so the page the browser ends on won't load. Paste its whole address here and press Enter:", st.CallbackPort))
		case st.CallbackBlocked != "":
			fmt.Println(amber.Render("!"), fmt.Sprintf("Another program has port %d, where the sign-in comes back, so the page the browser ends on won't finish it. Paste its whole address here and press Enter:", st.CallbackPort))
		default:
			fmt.Println("If the page the browser ends on won't load (magpie on a server or in Docker), paste its whole address here and press Enter:")
		}
		id := st.ID
		go func() {
			lines := bufio.NewScanner(os.Stdin)
			for lines.Scan() {
				if current, ok := provider.SignInStatus(id); !ok || current.State != "waiting" {
					return
				}
				if err := provider.SubmitSignInCallback(id, lines.Text()); err != nil {
					fmt.Println(err)
					continue
				}
				return
			}
		}()
	}
	st, err = provider.WaitSignIn(ctx, st.ID)
	if err != nil {
		return err
	}
	switch st.State {
	case "done":
		defer sayStillOff(agentID)
		who := shownAccount(agentID, st.User) // the hint keeps the account, as typed
		if st.Again {
			fmt.Println(green.Render("✓"), who, "is already listed — its sign-in was renewed")
		} else if st.Using {
			fmt.Println(green.Render("✓"), agentID, "is signed in as", who)
		} else if strings.HasPrefix(agentID, "copilot") {
			fmt.Println(green.Render("✓"), "added", who, muted.Render("· with the other Copilot accounts in magpie's window"))
		} else {
			fmt.Println(green.Render("✓"), "added", who, muted.Render("· use it: magpie accounts switch "+agentID+" "+st.User))
		}
		return nil
	case "failed":
		return fmt.Errorf("sign-in didn't finish: %s", st.Error)
	}
	return fmt.Errorf("sign-in canceled")
}

// importUsage is how `magpie accounts import` is run.
const importUsage = "usage: magpie accounts import <codex|claude|antigravity|factory|<plugin>> <file>... [--yes] | magpie accounts import codex <file>... --access-only [--yes] | magpie accounts import <codex|claude> <file>... [--proxy <proxy>] [--email <email> --workspace <workspace>] [--yes]"

// importAccounts: `magpie accounts import <agent> <file>... [--yes]` brings
// in accounts from other tools' files, as the window's "Import accounts from
// a file…" does (#1453): Codex's auth.json, codexbar's config.json, and
// Cockpit Tools', CLIProxyAPI's and Sub2API's exports for ChatGPT; Claude
// Code's .credentials.json, claude-swap's export (cswap --export) and
// CLIProxyAPI's for Claude; Antigravity Cockpit's, Antigravity Manager's
// and CLIProxyAPI's for Antigravity (Factory's API keys go to its plugin,
// with accounts add factory). The files are only
// read. What importing does to the tool the file came from is said first,
// and nothing is imported until that is agreed to (--yes agrees).
// openInBrowser opens url in the user's browser. It is a variable so the
// tests can have it go nowhere without starting a program (noBrowser).
var openInBrowser = openURLInBrowser

func openURLInBrowser(url string) {
	// the link is printed beside it, to open by hand when this fails (#2043)
	if err := proc.OpenBrowser(url); err != nil {
		fmt.Fprintln(os.Stderr, "magpie couldn't open the browser:", err)
	}
}

// refreshAccounts: `magpie accounts refresh` renews the sign-in of every
// saved ChatGPT account, and every saved Claude account, on or off (Claude
// Code's /usage run in its own directory), the agent isn't signed in to
// now — what the gateway does every eight days, for a magpie that isn't
// left running (cron, launchd). A sign-in the vendor refuses is marked as
// needing a new one.
func refreshAccounts(asJSON bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rs := provider.RenewLogins(ctx, 0)
	if asJSON {
		b, _ := json.MarshalIndent(rs, "", "  ")
		fmt.Println(string(b))
	}
	failed := 0
	for _, r := range rs {
		if r.Err != "" {
			failed++
		}
		if asJSON {
			continue
		}
		switch {
		case r.Renewed:
			fmt.Println(green.Render("✓"), r.Agent, shownAccount(r.Agent, r.User), muted.Render("renewed"))
		default:
			fmt.Println(muted.Render("✗"), r.Agent, shownAccount(r.Agent, r.User), muted.Render(r.Err))
		}
	}
	if !asJSON && len(rs) == 0 {
		fmt.Println(muted.Render("no saved Claude or ChatGPT accounts besides the ones the agents are signed in to"))
	}
	if !asJSON {
		for _, a := range []string{"claude", "codex"} {
			for _, l := range provider.Logins(a) {
				if l.Active {
					fmt.Println(muted.Render("·"), a, shownAccount(a, l.User), muted.Render("signed in now · "+a+" renews it itself"))
				}
			}
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d accounts couldn't be renewed", failed, len(rs))
	}
	return nil
}

// checkinWorkBuddy: `magpie accounts checkin` — WorkBuddy's daily check-in
// (签到) for each WorkBuddy (China) account not in yet today, and Trae CN's
// (每日签到) for each Trae CN account, and MiniMax Code's for each MiniMax
// Code account, and Qoder's daily credits for each Qoder account, and each
// plugin's own check-in (auth.checkin) for its accounts, now, and how each
// stands. The
// settings do it on their own once a day.
func checkinWorkBuddy(asJSON bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rs := checkinAll(ctx)
	if rs == nil {
		rs = []provider.WorkBuddyCheckin{}
	}
	if asJSON {
		b, _ := json.MarshalIndent(rs, "", "  ")
		fmt.Println(string(b))
	}
	failed := 0
	for _, r := range rs {
		if r.Outcome == provider.CheckinFailed {
			failed++
		}
		if asJSON {
			continue
		}
		if r.Name != "" {
			r.User = r.Name + " (" + r.User + ")" // by the name the user gave it
		}
		switch r.By {
		case "trae":
			r.User = "Trae CN " + r.User
		case "minimax":
			r.User = "MiniMax Code " + r.User
		case "qoder":
			r.User = "Qoder " + r.User
		default:
			if r.Vendor != "" {
				r.User = strings.TrimSpace(r.Vendor + " " + r.User)
			}
		}
		// an answer that may be the vendor's day before: asked again
		// later (#3326)
		later := ""
		if r.Again {
			later = " · magpie asks again later"
			if r.Outcome == provider.CheckinDone {
				fmt.Println(muted.Render("·"), r.User, muted.Render("says already checked in · its day may not have turned"+later))
				continue
			}
		}
		switch r.Outcome {
		case provider.CheckinClaimed, provider.CheckinDone:
			line := fmt.Sprint(green.Render("✓"), " ", r.User, " checked in today")
			if r.Credit > 0 {
				line += fmt.Sprintf(" +%g", r.Credit)
			}
			if r.Streak > 0 {
				line += muted.Render(fmt.Sprintf(" · a %d-day streak", r.Streak))
			}
			if r.Outcome == provider.CheckinDone || !r.Asked {
				line += muted.Render(" · already")
			}
			fmt.Println(line)
		// why, in the vendor's or plugin's words, beside the label: a bare
		// "no check-in event now" left the user guessing (plugins#304)
		case provider.CheckinIneligible:
			fmt.Println(muted.Render("·"), r.User, muted.Render("not eligible for the check-in"+checkinWhy(r.Msg)+later))
		case provider.CheckinInactive:
			fmt.Println(muted.Render("·"), r.User, muted.Render("no check-in event now"+checkinWhy(r.Msg)+later))
		case provider.CheckinCaptcha:
			fmt.Println(muted.Render("·"), r.User, muted.Render(strings.TrimSpace("asks for a captcha: check in in its own app "+r.Msg)))
		case provider.CheckinOwnApp:
			// Trae CN's 9074 (#808): Trae CN refused the claim (#1920);
			// WorkBuddy's check-in answered 401 while the sign-in works
			if r.By == "trae" {
				fmt.Println(muted.Render("·"), r.User, muted.Render(provider.TraeRefusedWords))
				break
			}
			name := r.Vendor
			if r.By == "" {
				name = "WorkBuddy"
			}
			fmt.Println(muted.Render("·"), r.User, muted.Render(name+" only gives check-in credits to its own app; check in in the "+name+" app"))
		default:
			fmt.Println(muted.Render("✗"), r.User, muted.Render(r.Msg))
		}
	}
	if !asJSON && len(rs) == 0 {
		fmt.Println(muted.Render("no WorkBuddy (China), Trae CN, MiniMax Code or Qoder account is signed in"))
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d accounts couldn't check in", failed, len(rs))
	}
	return nil
}

// checkinAll checks in every account that has a daily check-in: the
// built-ins' and each plugin's; a test's seam.
var checkinAll = func(ctx context.Context) []provider.WorkBuddyCheckin {
	rs := append(provider.CheckInWorkBuddy(ctx), provider.CheckInTrae(ctx)...)
	rs = append(rs, provider.CheckInMiniMax(ctx)...)
	rs = append(rs, provider.CheckInQoder(ctx)...)
	return append(rs, provider.CheckInPlugins(ctx)...)
}

// checkinWhy is why a check-in had nothing to claim, in the vendor's or
// plugin's own words, set after its label (plugins#304); empty without.
func checkinWhy(msg string) string {
	if msg = strings.TrimSpace(msg); msg != "" {
		return " · " + msg
	}
	return ""
}

// accountNamed is the saved account of agent that user names: its name as
// magpie lists it ("a@b.com · Team"), the email alone when only one of the
// agent's accounts has it, or the name the user gave it (alias), when that
// is one account's and no other's email (provider.AccountByName).
func accountNamed(agent, user string) (string, error) {
	user = strings.TrimSpace(user)
	if agent == "copilot" {
		// "mona@github.com" is github.com's mona, named "mona"
		if login, host, ok := strings.Cut(user, "@"); ok {
			if h, err := provider.CopilotHost(host); err == nil {
				user = provider.CopilotAccountName(login, h)
			}
		}
	}
	ls := provider.Logins(agent)
	users := make([]string, 0, len(ls))
	for _, l := range ls {
		users = append(users, l.User)
	}
	if u, err := provider.AccountByName(agent, users, user); err != nil || u != "" {
		return u, err
	}
	var names, same []string
	for _, l := range ls {
		if strings.EqualFold(l.User, user) {
			return l.User, nil
		}
		names = append(names, l.User)
		if email, _, _ := strings.Cut(l.User, " · "); strings.EqualFold(strings.TrimSpace(email), user) {
			same = append(same, l.User)
		} else if login, _, _ := strings.Cut(l.User, "@"); agent == "copilot" && strings.EqualFold(login, user) {
			// a Copilot login alone names its one account on an
			// enterprise's host (#1220)
			same = append(same, l.User)
		}
	}
	switch {
	case len(same) == 1:
		return same[0], nil
	case len(same) > 1 && agent == "copilot":
		return "", fmt.Errorf("copilot has %d accounts of %s: %q — name one in full (<login>@<name>.ghe.com) or add --host <name>.ghe.com", len(same), user, same)
	case len(same) > 1:
		return "", fmt.Errorf("%s has %d accounts of %s: %q — name one in full", agent, len(same), user, same)
	case len(names) == 0:
		return "", fmt.Errorf("no saved %s accounts · add one: magpie accounts add %s", agent, agent)
	}
	return "", fmt.Errorf("no saved %s account %q · its accounts: %q", agent, user, names)
}

// shownAccount is the account user of id (an agent's or a provider's) as
// a message names it: by the name the user gave it, the account itself
// beside it, as a command takes either ("work (a@b.com)"); user alone
// when it has none (quentin_hsu on X).
func shownAccount(id, user string) string {
	if n := provider.AccountLabelOf(id, user); n != "" && n != user {
		return n + " (" + user + ")"
	}
	return user
}

// accessOnlyCmd is `magpie accounts access-only codex <email> [on|off]`:
// a saved ChatGPT account kept access token only (EastonXvii on X), so
// magpie never renews its sign-in and another computer signed in to it
// stays signed in. With no on or off it says which it is.
func accessOnlyCmd(args []string) error {
	const usage = "usage: magpie accounts access-only codex <email> [on|off]"
	if len(args) < 2 || len(args) > 3 || !strings.EqualFold(args[0], "codex") {
		return fmt.Errorf("%s", usage)
	}
	user, err := accountNamed("codex", args[1])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		for _, l := range provider.Logins("codex") {
			if l.User == user {
				if l.AccessOnly {
					fmt.Println("on · magpie uses its access token and never renews its sign-in")
				} else {
					fmt.Println("off · magpie renews its sign-in as it runs out")
				}
				return nil
			}
		}
		return fmt.Errorf("no saved codex account %q", user)
	}
	var on bool
	switch strings.ToLower(args[2]) {
	case "on":
		on = true
	case "off":
	default:
		return fmt.Errorf("%s", usage)
	}
	if err := provider.SetLoginAccessOnly("codex", user, on); err != nil {
		return err
	}
	who := shownAccount("codex", user)
	if on {
		fmt.Println(green.Render("✓"), who, "is kept access token only: magpie never renews its sign-in, and stops using it once its access token runs out")
	} else {
		fmt.Println(green.Render("✓"), "magpie renews", who+"'s sign-in again; the place it came from is signed out of it at the next renewal")
	}
	return nil
}

// switchOnlyCmd is `magpie accounts switch-only <codex|claude|agy-cli> [on|off]`:
// magpie only switches the agent's own sign-in to the next account with
// room. Codex's requests are then never sent through the gateway for
// account failover (#1907); Claude's accounts serve no request through the
// gateway (provider.KeptToAgent, myduso on Discord). With no on or off it
// says which it is.

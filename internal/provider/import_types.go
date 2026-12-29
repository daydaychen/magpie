package provider

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// ImportedAccount is what became of one account in an import.
type ImportedAccount struct {
	// User is the account's email, or "#n" (its place in the file) when
	// the file doesn't say and Google wasn't asked or didn't answer.
	User string `json:"user"`
	// Status: "added", "updated" (in magpie already, now with this
	// sign-in), "exists" (in magpie already with this very sign-in),
	// "failed".
	Status string `json:"status"`
	Plan   string `json:"plan,omitempty"`
	Error  string `json:"error,omitempty"`
	// File is the place (from 1) of a file, among several imported at
	// once, that held no account to read: User is empty then, and Error
	// says why. A file that can't be read is said so, never passed over.
	File int `json:"file,omitempty"`
}

func freeID(id string) string {
	taken := map[string]bool{"magpie": true}
	for _, id := range accountIDs {
		taken[id] = true
	}
	for _, pp := range plugin.Cached() { // signed in or not, as a built-in's
		taken[PluginID(pp.ID)] = true
	}
	for _, p := range All() {
		taken[p.ID] = true
	}
	// an id a provider had is taken too: its calls are recorded under it
	// (Renames), and one added under it would be counted from then on
	// only, its own history read apart from the renamed one's
	for _, p := range load().Providers {
		taken[p.ID] = true
		for _, w := range p.Was {
			taken[w] = true
		}
	}
	for n, try := 2, id; ; n++ {
		if !taken[try] {
			return try
		}
		try = id + "-" + itoa(n)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func sameProvider(a, b Provider) bool {
	if !maps.Equal(cleanHeaders(a.Headers), cleanHeaders(b.Headers)) {
		return false
	}
	has := a.Key == b.Key
	for _, k := range a.Keys {
		has = has || k.Key == b.Key
	}
	if !has {
		return false
	}
	hosts := map[string]bool{}
	for _, u := range []string{a.Chat, a.Responses, a.Anthropic, a.Gemini, a.Decide} {
		if h := hostOf(u); h != "" {
			hosts[h] = true
		}
	}
	for _, u := range []string{b.Chat, b.Responses, b.Anthropic, b.Gemini} {
		if hosts[hostOf(u)] {
			return true
		}
	}
	return false
}

func hostOf(raw string) string { return hostParts(raw).host }

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func sqlitePath(path string) string {
	p := filepath.ToSlash(path)
	if len(p) >= 2 && p[1] == ':' {
		p = "/" + p
	}
	return p
}

// openReadOnly opens another app's SQLite database without writing to it,
// waiting out the app's own writes.
func openReadOnly(path string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: sqlitePath(path), RawQuery: "mode=ro&_pragma=busy_timeout(3000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, errors.New("can't open " + path + ": " + err.Error())
	}
	return db, nil
}

// OpenReadOnly opens another app's SQLite database without writing to it.
func OpenReadOnly(path string) (*sql.DB, error) { return openReadOnly(path) }

const maxGoogleImport = 200

// agyLoginEnv is what a terminal opened now has for a variable.
var agyLoginEnv = proc.LoginEnv

// endpoints are the base URLs an entry names, by protocol.
type endpoints struct{ chat, responses, anthropic, gemini string }

// imported builds the provider for an entry: a preset's when the entry
// points at one magpie knows, a custom one otherwise.
func imported(name, key string, e endpoints, models []string) (Provider, string) {
	e.chat, e.responses, e.anthropic, e.gemini = cleanBase(e.chat), cleanBase(e.responses), cleanBase(e.anthropic), cleanBase(e.gemini)
	for _, u := range []*string{&e.chat, &e.responses, &e.anthropic} {
		if m, ok := movedEndpoints[strings.ToLower(*u)]; ok {
			*u = cmp.Or(m.chat, m.responses, m.anthropic)
		}
	}
	for _, u := range []string{e.chat, e.responses, e.anthropic, e.gemini} {
		if u == "" {
			continue
		}
		pu, err := url.Parse(u)
		if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || !validImportHost(pu) {
			return Provider{}, "its base URL isn't valid"
		}
		if gatewayURL(pu) {
			return Provider{}, "it points at magpie itself"
		}
	}
	if e.chat == "" && e.responses == "" && e.anthropic == "" && e.gemini == "" {
		return Provider{}, "it has no base URL"
	}
	p := Provider{ID: Slug(name), Name: name, Key: key, Chat: e.chat, Responses: e.responses, Anthropic: e.anthropic, Gemini: e.gemini, Models: models}
	if p.IsAzure() {
		p = asAzure(p)
	} else if pr, r, exact := presetAt(e); pr != nil {
		p.ID, p.Icon, p.Catalog = pr.ID, pr.Icon, pr.Catalog
		if r != nil {
			p.Catalog = cmp.Or(r.Catalog, pr.Catalog)
		}
		if exact {
			p.Preset, p.Website, p.KeysURL = pr.ID, pr.Website, pr.KeysURL
			p.Chat, p.Responses, p.Anthropic = pr.Chat, pr.Responses, pr.Anthropic
			if r != nil {
				p.atRegionOf(pr, *r)
				p.Decide = ""
			}
			if n := strings.ToLower(name); n == "" || n == "default" {
				p.Name = pr.Name
			}
		}
	}
	if p.Key == "" && !keyOptional(p) {
		return Provider{}, "it has no API key"
	}
	return p, ""
}

func validImportHost(u *url.URL) bool {
	host, port := u.Hostname(), u.Port()
	if host == "" {
		return false
	}
	bracketed := strings.HasPrefix(u.Host, "[")
	if bracketed != strings.Contains(host, ":") || bracketed && net.ParseIP(host) == nil {
		return false
	}
	if port == "" && strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return strings.Contains(host, ".") || strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil || port != ""
}

func cleanBase(u string) string {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if u != "" && !strings.Contains(u, "://") {
		u = "https://" + u
	}
	return u
}

func gatewayURL(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	if h != "localhost" {
		ip := net.ParseIP(h)
		if ip == nil || !ip.IsLoopback() {
			return false
		}
	}
	for _, a := range []string{settings.GatewayAddr(), settings.SavedAddr()} {
		if _, p, err := net.SplitHostPort(a); err == nil && u.Port() == p {
			return true
		}
	}
	return false
}

func presetAt(e endpoints) (*PresetDef, *Region, bool) {
	given := map[string]string{"chat": e.chat, "responses": e.responses, "anthropic": e.anthropic}
	at := func(chat, responses, anthropic string) (hit, exact bool) {
		own := map[string]string{"chat": chat, "responses": responses, "anthropic": anthropic}
		exact = true
		for k, u := range given {
			if u == "" {
				continue
			}
			if own[k] != "" && hostOf(own[k]) == hostOf(u) || hostOf(chat) == hostOf(u) || hostOf(anthropic) == hostOf(u) {
				hit = true
			}
			if !strings.EqualFold(own[k], u) {
				exact = false
			}
		}
		return hit, exact
	}
	var first *PresetDef
	var firstNear *Region
	for i := range presets {
		pr := &presets[i]
		if pr.Kind == KindLocal {
			continue
		}
		hit, exact := at(pr.Chat, pr.Responses, pr.Anthropic)
		if hit && exact {
			return pr, nil, true
		}
		var near *Region
		for j := range pr.Regions {
			r := &pr.Regions[j]
			if r.Chat == "" && r.Responses == "" && r.Anthropic == "" {
				continue
			}
			if hit, exact := at(r.Chat, r.Responses, r.Anthropic); exact && hit {
				return pr, r, true
			} else if hit && near == nil {
				near = r
			}
		}
		if first == nil && hit {
			first = pr
		} else if first == nil && near != nil {
			first, firstNear = pr, near
		}
	}
	return first, firstNear, false
}

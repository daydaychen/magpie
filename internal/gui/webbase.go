package gui

import (
	"net/http"
	"os"
	"strings"
)

// webBase is MAGPIE_WEB_BASE: the path prefix magpie web is served under
// (for example "/magpie/web"), "" at the root. A reverse proxy such as
// Tailscale Serve strips the prefix before passing the request on.
func webBase() string {
	b := strings.TrimSpace(os.Getenv("MAGPIE_WEB_BASE"))
	if b == "" || b == "/" {
		return ""
	}
	if !strings.HasPrefix(b, "/") {
		b = "/" + b
	}
	return strings.TrimRight(b, "/")
}

// reqBase is webBase for a request that came through Tailscale Serve, and
// "" for a local request: local access stays at the root path.
func reqBase(r *http.Request) string {
	if r == nil {
		return ""
	}
	if r.Header.Get("Tailscale-User-Login") != "" || r.Header.Get("Tailscale-Headers-Info") != "" || r.Header.Get("X-Forwarded-Host") != "" {
		return webBase()
	}
	return ""
}

// webURLFor prefixes a root-relative path on this server with base.
func webURLFor(b, p string) string {
	if b == "" || !strings.HasPrefix(p, "/") || p == b || strings.HasPrefix(p, b+"/") {
		return p
	}
	return b + p
}

// webURL prefixes a root-relative path with webBase.
func webURL(p string) string { return webURLFor(webBase(), p) }

// cookiePathFor is the page cookie's Path under base.
func cookiePathFor(b string) string {
	if b != "" {
		return b + "/"
	}
	return "/"
}

// stripWebBase removes webBase from a request path, so the page answers
// directly at its prefix as well as behind a proxy that strips it.
func stripWebBase(next http.Handler) http.Handler {
	b := webBase()
	if b == "" {
		return next
	}
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == b {
			http.Redirect(rw, r, b+"/", http.StatusSeeOther)
			return
		}
		if strings.HasPrefix(r.URL.Path, b+"/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, b)
			if r2.URL.RawPath != "" {
				r2.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, b)
			}
			next.ServeHTTP(rw, r2)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

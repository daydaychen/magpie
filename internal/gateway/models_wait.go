package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
)

// listTag is a list answer's ETag: of the bytes answered, so it moves
// exactly when what a client would fetch does.
func listTag(status int, body []byte) string {
	h := sha256.New()
	h.Write([]byte(strconv.Itoa(status)))
	h.Write(body)
	return `"ml-` + hex.EncodeToString(h.Sum(nil)[:12]) + `"`
}

// listAnswer is the list as r would be answered it now.
type listAnswer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *listAnswer) Header() http.Header { return a.header }
func (a *listAnswer) WriteHeader(code int) {
	if a.status == 0 {
		a.status = code
	}
}
func (a *listAnswer) Write(b []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	return a.body.Write(b)
}

// listModelsTagged answers r's list with its ETag and 304 with no body
// when r's If-None-Match names it already. The answer depends on who asks
// (a key's models, an agent's picks), so a cache must ask again each time
// (private, no-cache), and the tag is of the bytes this caller would be
// answered.
func (s *Server) listModelsTagged(w http.ResponseWriter, r *http.Request) {
	a := &listAnswer{header: w.Header()}
	s.listModels(a, r)
	if a.status == 0 {
		a.status = http.StatusOK
	}
	if a.status != http.StatusOK {
		w.WriteHeader(a.status)
		w.Write(a.body.Bytes())
		return
	}
	tag := listTag(a.status, a.body.Bytes())
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if tagNamed(r.Header.Get("If-None-Match"), tag) {
		w.Header().Del("Content-Type")
		w.Header().Del("Content-Length")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write(a.body.Bytes())
}

// tagNamed reports whether an If-None-Match value names tag: one of its
// comma-separated tags, weak or strong (RFC 9110's weak comparison), or *.
func tagNamed(ifNoneMatch, tag string) bool {
	want := strings.TrimPrefix(tag, "W/")
	for t := range strings.SplitSeq(ifNoneMatch, ",") {
		t = strings.TrimSpace(t)
		if t == "*" || t != "" && strings.TrimPrefix(t, "W/") == want {
			return true
		}
	}
	return false
}

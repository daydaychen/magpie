package gateway

import (
	"net"
	"net/http"
	"strconv"
	"time"
)

// shortDrain is how long the gateway's end waits for its requests when
// nothing serves the port after it: a quit, or a restart that waits.
var shortDrain = 2 * time.Second

// Drain readies the gateway's end for a stop that should cut nothing: a
// SIGTERM to `magpie serve`, which is how Kubernetes, Docker and a service
// manager end it (a rolling update's old pod). GET / answers 503 from now
// on, so a readiness probe (`magpie healthcheck`) takes this magpie out of
// its Service, and once ctx ends the requests in flight, a stream an agent
// is reading included, are given grace to finish rather than shortDrain's
// 2s. The listener closes as ctx ends, as before: new connections go to
// the next magpie, or are refused.
func (s *Server) Drain(grace time.Duration) {
	s.grace.Store(int64(grace))
	s.draining.Store(true)
}

// Draining: Drain was called.
func (s *Server) Draining() bool { return s.draining.Load() }

// Grace is the grace Drain gave, shortDrain before it was called.
func (s *Server) Grace() time.Duration {
	if g := time.Duration(s.grace.Load()); g > 0 {
		return g
	}
	return shortDrain
}

// closesOnDrain has each reply the gateway gives once it drains (a SIGTERM,
// Drain) close its connection, so the agent's next request dials the magpie
// serving the port after this one (the Service's next pod) rather than going
// out on a connection this one's end closes. A rolling update's old pod keeps
// the connections agents kept alive to it, and its end closed each one after
// the reply under way, which said nothing of it: the agent's next request
// on it was refused (a broken pipe), once for each such connection.
func (s *Server) closesOnDrain(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.draining.Load() {
			w.Header().Set("Connection", "close")
		}
		h.ServeHTTP(w, r)
	})
}

// drainFor is how long the gateway's end waits for the requests in flight.
func (s *Server) drainFor() time.Duration {
	if g := time.Duration(s.grace.Load()); g > 0 {
		return g // Drain's
	}
	return shortDrain
}

// sameAddr is whether a listens where addr names: the same port, on the
// same IP or both on every interface.
func sameAddr(a net.Addr, addr string) bool {
	ta, ok := a.(*net.TCPAddr)
	if !ok {
		return false
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port != strconv.Itoa(ta.Port) {
		return false
	}
	if host == "" {
		return ta.IP == nil || ta.IP.IsUnspecified()
	}
	ips := []net.IP{net.ParseIP(host)}
	if ips[0] == nil {
		// a name (localhost): any of its addresses
		var err error
		if ips, err = net.LookupIP(host); err != nil {
			return false
		}
	}
	for _, ip := range ips {
		if ip.IsUnspecified() {
			if ta.IP == nil || ta.IP.IsUnspecified() {
				return true
			}
		} else if ip.Equal(ta.IP) {
			return true
		}
	}
	return false
}

// Addr is where the gateway listens, "" before it does.
func (s *Server) Addr() string {
	s.lnMu.Lock()
	defer s.lnMu.Unlock()
	if s.ln == nil || s.offline() {
		return ""
	}
	return s.ln.Addr().String()
}

package gateway

import (
	"net"
)

// ListenTCP is net.Listen; tests, here and in internal/gui, have it fail
// as Windows does for a port it reserves.
var ListenTCP = net.Listen

// Listen listens on addr.
func Listen(addr string) (net.Listener, error) {
	return ListenTCP("tcp", addr)
}

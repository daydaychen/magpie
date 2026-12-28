package gui

import (
	"net/http"

)

// writeStateJSON writes s to rw as writeJSON does, and returns keepState's
// sum of it (encodedSum(keptFile(s))).
func writeStateJSON(rw http.ResponseWriter, s stateJSON) ([32]byte, bool) {
	writeJSON(rw, s)
	sum, err := encodedSum(keptFile(s))
	return sum, err == nil
}

package cli

import (
	"os"
	"strings"
)

// tildePath writes ~ for this user's home folder at the start of p.
func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

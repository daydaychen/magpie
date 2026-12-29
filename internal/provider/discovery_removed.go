package provider

import (
	"errors"
	"os"
)

var errAccountDiscoveryOff = errors.New("subscription account discovery was removed")

// readAccountFile reads a file.
func readAccountFile(path string) ([]byte, error) { return os.ReadFile(path) }

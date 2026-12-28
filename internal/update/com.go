package update

// ComEnv is set by a console launcher for the app it runs: the standard
// handles it hands over are the terminal's console or a redirection, and
// its console is the one to borrow (cli's console_windows.go).
const ComEnv = "MAGPIE_COM"

// EnsureCompanion writes the magpie.com console companion beside exe. This
// fork ships no launcher, so there is nothing to write.
func EnsureCompanion(string) error { return nil }

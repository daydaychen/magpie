package provider

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/steady"
)

// writeFileAtomic writes b to path through a temp file renamed over it.
func writeFileAtomic(path string, b []byte) error {
	path, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return err
	}
	return writeChanged(path, b, 0o600) // on the disk before it is renamed in (#1505)
}

// writeFileEphemeral is writeFileAtomic without the flush to the disk
// first: for state that is only a hint read again after a restart (who
// answered last, say), where losing the last moment's in a crash costs a
// look-up and not data. A rename still shows a reader either the old or
// the new file, never half of one.
func writeFileEphemeral(path string, b []byte) error {
	path, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = steady.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	steady.RemoveStaleTemps(path)
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// ansi strips terminal escapes from a CLI's output.
var ansi = lazyre.New(`\x1b\[[0-9;?]*[A-Za-z]`)

// linkWait is how long a login command has to print its link.
var linkWait = 30 * time.Second

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// GrokHome is where the CLI keeps its sign-in and settings.
func GrokHome() string {
	if h := appdir.Getenv("GROK_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".grok")
}

// GrokBase is where a Grok account's requests go; a var so tests can
// point it elsewhere.
var GrokBase = "https://cli-chat-proxy.grok.com/v1"

// cursorCLIMark is the Cursor plugin's sign-in that reads cursor-agent's token.
const cursorCLIMark = "cursor-agent"

// cursorLoginURL is a login command's link in its output.
var cursorLoginURL = lazyre.New(`https://\S+`)

// cursorLevelRank orders reasoning effort levels, lowest first.
var cursorLevelRank = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// ZCodeZaiBase is Z.ai's API root.
const ZCodeZaiBase = "https://api.z.ai/api/anthropic"

// wbNum is a capacity the billing API sends as a JSON string ("3300",
// "438.88000002"), though it occasionally comes as a bare number; it parses
// either, and an empty or unparseable value reads as 0.
type wbNum float64

func (n *wbNum) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*n = wbNum(f)
	return nil
}

package gui

import (
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// downloads is where an export is saved: the Downloads folder the system
// keeps, else home/Downloads, else home when there is none.
func downloads() string {
	home, _ := os.UserHomeDir()
	for _, d := range []string{appdir.Downloads(), filepath.Join(home, "Downloads")} {
		if d != "" && isDir(d) {
			return d
		}
	}
	return home
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

package gui

import (
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
)

// translateAuto is the model a translation or a group draft is done with
// when none is picked for it: memory's pick, else Image recognition's,
// else the automatic one.
func translateAuto() (string, error) {
	st, err := memdistill.Load()
	if err != nil {
		return "", err
	}
	if m := st.Model; m != "" && (st.On || st.Dream) && pickFound(m) {
		return m, nil
	}
	if v := provider.HeldSettings().Vision; v != "" && v != "off" && pickFound(v) {
		return v, nil
	}
	return distillAuto(), nil
}

// translateMissing is the Translate the user picked when magpie can't
// find it any more, for the row to say; "" otherwise.
func translateMissing(v string) string {
	if v != "" && v != "off" && !pickFound(v) {
		return v
	}
	return ""
}

func pickFound(m string) bool {
	_, _, ok := provider.Resolve(m)
	return ok
}

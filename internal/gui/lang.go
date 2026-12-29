package gui

import "github.com/yetone/magpie/internal/uilang"

// trayLang is the language the page picks, as uilang.Pick decides it.
func trayLang(pref string, system func() string) string { return uilang.Pick(pref, system) }

// systemLang is the system's language (uilang.System).
func systemLang() string { return uilang.System() }

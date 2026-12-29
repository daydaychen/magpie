package omarchy

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
)

// Hyprland is whether magpie runs under Hyprland, Omarchy's compositor or
// anyone else's. A Wayland window can't place itself there, so a tray panel
// that asks to go under its icon opens wherever Hyprland floats it (the
// middle of the screen), framed and dimmed like any other window.
func Hyprland() bool {
	return runtime.GOOS == "linux" && os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != ""
}

// PanelGap is how far a drop-down panel keeps from the bar and the screen's
// edge, as Omarchy's own popups do.
const PanelGap = 6

type hyprMonitor struct {
	Name          string
	X, Y          int
	Width, Height int
	Scale         float64
	Transform     int
	Reserved      [4]int // left, top, right, bottom
}

// size is the monitor's size in layout coordinates, the ones windows and
// the cursor are placed in.
func (m hyprMonitor) size() (w, h int) {
	s := m.Scale
	if s <= 0 {
		s = 1
	}
	w, h = int(float64(m.Width)/s+.5), int(float64(m.Height)/s+.5)
	if m.Transform%2 == 1 { // turned 90° or 270°
		w, h = h, w
	}
	return w, h
}

// panelAt takes the cursor in layout coordinates, across every monitor (as
// hyprctl cursorpos gives it), and answers from the corner of the one it is
// on.
func panelAt(width, cx, cy int, mons []hyprMonitor) (mon string, x, y, maxH int, ok bool) {
	for _, m := range mons {
		w, h := m.size()
		if cx < m.X || cx >= m.X+w || cy < m.Y || cy >= m.Y+h {
			continue
		}
		left, right := m.Reserved[0]+PanelGap, w-m.Reserved[2]-PanelGap
		x = max(left, min(right-width, cx-m.X-width/2))
		y = m.Reserved[1] + PanelGap
		return m.Name, x, y, h - m.Reserved[3] - PanelGap - y, true
	}
	return "", 0, 0, 0, false
}

// panelRule is PlacePanel's rule. The monitor is named so that the move
// counts from the corner of the one clicked, not from whichever Hyprland
// would have opened the panel on.
func panelRule(title, mon string, x, y int) string {
	on := ""
	if mon != "" {
		on = "monitor = " + strconv.Quote(mon) + ", "
	}
	return fmt.Sprintf(`hl.window_rule({ name = "magpie-panel", match = { title = %s }, tag = "-default-opacity", float = true, pin = true, border_size = 0, no_shadow = true, opacity = "1 1", no_anim = true, %smove = { %d, %d } })`,
		strconv.Quote("^"+regexpQuote(title)+"$"), on, x, y)
}

// Clicks are how the panel closes on a click outside it, as Omarchy's own
// drop-downs do. Losing focus can't say so here: Omarchy has focus follow
// the mouse, so the pointer merely passing over another window takes it,
// and Hyprland tells a program nothing of clicks on others. While the panel
// is open, a left-click bind that lets the click through (non_consuming)
// announces each one on Hyprland's event socket, and WatchClicks hears it.
const clickEvent = "magpie-click"

func outside(x, y int, at, size [2]int) bool {
	if y < at[1]-PanelGap { // the bar
		return false
	}
	return x < at[0] || x >= at[0]+size[0] || y < at[1] || y >= at[1]+size[1]
}

func regexpQuote(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != ' ' && c != '-' && c != '_' {
			b = append(b, '\\')
		}
		b = append(b, s[i])
	}
	return string(b)
}

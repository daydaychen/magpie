package update

import "testing"

func TestNewerAndReleased(t *testing.T) {
	if !Newer("0.1.10", "0.1.9") || Newer("0.1.9", "0.1.10") || !Newer("1.0.0", "1.0.0-beta.1") {
		t.Fatal("version order")
	}
	if Released("dev") || Released("0bcb2cc-dirty") || Released("v0.1.0-3-g0bcb2cc") {
		t.Fatal("a source build is not a release")
	}
	if !Released("0.1.5880") || !Released("v1.2.3-rc.1") {
		t.Fatal("a release")
	}
}

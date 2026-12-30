package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Records older than usageHotDays move from usage.jsonl to the monthly
// gzipped archive, and Load, Visit and the log snapshot still see every
// call, the archived ones beside the recent ones.
func TestLedgerRotatesOldRecordsToArchive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	now := time.Now()
	old := Record{Time: now.AddDate(0, 0, -10), Agent: "codex", Provider: "p", Model: "m", Input: 11}
	recent := Record{Time: now.Add(-time.Hour), Agent: "codex", Provider: "p", Model: "m", Input: 22}
	Append(old)
	Append(recent)
	rotateLedger(now)

	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"in":11`) || !strings.Contains(string(b), `"in":22`) {
		t.Fatalf("the ledger after the rotation: %s", b)
	}
	archives := archiveFiles()
	if len(archives) != 1 || !strings.HasSuffix(archives[0], ".jsonl.gz") {
		t.Fatalf("archives: %v", archives)
	}
	recs := Load(time.Time{})
	if len(recs) != 2 || recs[0].Input != 11 || recs[1].Input != 22 {
		t.Fatalf("Load across the archive and the ledger: %+v", recs)
	}
	var visited []int
	Visit(time.Time{}, func(r Record) { visited = append(visited, r.Input) })
	if len(visited) != 2 {
		t.Fatalf("Visit read %v", visited)
	}
	snapshot := readLogSnapshot()
	if len(snapshot.blocks) == 0 {
		t.Fatal("the log snapshot has no blocks")
	}
	// a rotation with nothing old leaves the ledger alone
	before, _ := os.Stat(Path())
	rotateLedger(now)
	after, _ := os.Stat(Path())
	if before.ModTime() != after.ModTime() || before.Size() != after.Size() {
		t.Fatal("the ledger was rewritten with nothing to rotate")
	}
}

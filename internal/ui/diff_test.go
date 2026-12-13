package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/server"
)

func countPrefixLines(diff string, p byte) int {
	n := 0
	for _, line := range strings.Split(diff, "\n") {
		if len(line) > 0 && line[0] == p {
			n++
		}
	}
	return n
}

func TestBuildUnifiedDiffMinimalHunk(t *testing.T) {
	old := "alpha\nbravo\ncharlie\ndelta\necho\nfoxtrot\ngolf\nhotel\n"
	newText := strings.Replace(old, "charlie", "CHARLIE", 1)
	diff := buildUnifiedDiff(old, newText)
	if !strings.Contains(diff, "@@ -1,6 +1,6 @@\n") {
		t.Fatalf("header missing:\n%s", diff)
	}
	if got := countPrefixLines(diff, '-'); got != 1 {
		t.Fatalf("removed lines = %d, want 1:\n%s", got, diff)
	}
	if got := countPrefixLines(diff, '+'); got != 1 {
		t.Fatalf("added lines = %d, want 1:\n%s", got, diff)
	}
	if !strings.Contains(diff, "\n alpha\n") || !strings.Contains(diff, "\n-charlie\n+CHARLIE\n") {
		t.Fatalf("hunk body:\n%s", diff)
	}
	if strings.Contains(diff, "hotel") || strings.Contains(diff, "golf") {
		t.Fatalf("hunk should stop 3 lines after the change:\n%s", diff)
	}
}

func TestBuildUnifiedDiffCreateAndIdentical(t *testing.T) {
	diff := buildUnifiedDiff("", "one\ntwo\n")
	if diff != "@@ -0,0 +1,2 @@\n+one\n+two\n" {
		t.Fatalf("create diff = %q", diff)
	}
	if got := buildUnifiedDiff("same\n", "same\n"); got != "" {
		t.Fatalf("identical diff = %q, want empty", got)
	}
}

func TestStripPatchPreamble(t *testing.T) {
	patch := "Index: src/main.go\n===================================================================\n--- src/main.go\n+++ src/main.go\n@@ -1 +1 @@\n-x\n+y\n"
	got := stripPatchPreamble(patch)
	if !strings.HasPrefix(got, "--- src/main.go\n") {
		t.Fatalf("stripped = %q", got)
	}
	if got := stripPatchPreamble("--- a\n+++ a\n"); got != "--- a\n+++ a\n" {
		t.Fatalf("no preamble = %q", got)
	}
}

func TestBuildSnapshotToolPatchFromMetadata(t *testing.T) {
	raw := `[
	 {"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","content":[
	   {"type":"tool","id":"call_e","name":"edit","state":{"status":"completed","input":{"path":"/ws/main.go","oldString":"x","newString":"y"},"content":[{"type":"text","text":"Edited main.go (1 replacement)"}],"metadata":{"files":[{"file":"main.go","patch":"Index: main.go\n===================================================================\n--- main.go\n+++ main.go\n@@ -1 +1 @@\n-x\n+y\n","status":"modified","additions":1,"deletions":1}]}},"time":{"created":100,"completed":150}},
	   {"type":"tool","id":"call_w","name":"write","state":{"status":"completed","input":{"path":"/ws/new.txt","content":"one\ntwo\n"},"content":[{"type":"text","text":"Created file successfully: new.txt"}],"metadata":{}},"time":{"created":160,"completed":170}}
	 ]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	if len(m.Entries) != 2 {
		t.Fatalf("entries = %+v", m.Entries)
	}
	edit := m.Entries[0].Tool
	if edit.DiffPath != "main.go" || !strings.HasPrefix(edit.Diff, "--- main.go\n") || !strings.Contains(edit.Diff, "-x\n+y\n") {
		t.Fatalf("edit diff = %q path %q", edit.Diff, edit.DiffPath)
	}
	write := m.Entries[1].Tool
	if write.Diff != "@@ -0,0 +1,2 @@\n+one\n+two\n" || write.DiffPath != "/ws/new.txt" {
		t.Fatalf("write diff = %q path %q", write.Diff, write.DiffPath)
	}
	if stat := diffstat(write.Diff); stat != "+2" {
		t.Fatalf("write diffstat = %q, want +2", stat)
	}
}

package ui

import (
	"fmt"
	"testing"
)

func TestHistoryRecallRestoresDraft(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.historyAll = map[string][]string{"/ws": {"one", "two"}}
	app.model.SetDraft("draft")

	app.historyStep(-1)
	if app.model.Draft != "two" {
		t.Fatalf("first recall = %q", app.model.Draft)
	}
	app.historyStep(-1)
	if app.model.Draft != "one" {
		t.Fatalf("second recall = %q", app.model.Draft)
	}
	app.historyStep(-1)
	if app.model.Draft != "one" {
		t.Fatalf("clamped recall = %q", app.model.Draft)
	}
	app.historyStep(1)
	if app.model.Draft != "two" {
		t.Fatalf("forward = %q", app.model.Draft)
	}
	app.historyStep(1)
	if app.model.Draft != "draft" {
		t.Fatalf("restored draft = %q", app.model.Draft)
	}
}

func TestRecordHistoryCapsAndDedupes(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	for i := 0; i < maxPromptHistory+5; i++ {
		app.mu.Lock()
		app.recordHistoryLocked(fmt.Sprintf("p%d", i))
		app.mu.Unlock()
	}
	app.mu.Lock()
	app.recordHistoryLocked(fmt.Sprintf("p%d", maxPromptHistory+4))
	list := append([]string{}, app.historyAll["/ws"]...)
	app.mu.Unlock()
	if len(list) != maxPromptHistory {
		t.Fatalf("history len = %d", len(list))
	}
	if list[len(list)-1] != fmt.Sprintf("p%d", maxPromptHistory+4) {
		t.Fatalf("tail = %q", list[len(list)-1])
	}
	if list[0] != "p5" {
		t.Fatalf("head = %q", list[0])
	}
}

func TestPromptHistoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := map[string][]string{"/ws": {"a", "b"}}
	savePromptHistory(dir, want)
	got := loadPromptHistory(dir)
	if len(got["/ws"]) != 2 || got["/ws"][0] != "a" || got["/ws"][1] != "b" {
		t.Fatalf("loaded = %+v", got)
	}
	if all := loadPromptHistory(""); len(all) != 0 {
		t.Fatalf("no data dir loaded %+v", all)
	}
}

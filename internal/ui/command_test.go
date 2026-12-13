package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		text string
		name string
		args string
		ok   bool
	}{
		{"/usage", "usage", "", true},
		{"/model foo/bar", "model", "foo/bar", true},
		{"/EXIT", "exit", "", true},
		{"/usage extra words", "usage", "extra words", true},
		{"!ls -la", "shell", "ls -la", true},
		{"/compact", "", "", false},
		{"/resume", "resume", "", true},
		{"/link", "link", "", true},
		{"hello world", "", "", false},
		{"/", "", "", false},
		{"/us", "", "", false},
	}
	for _, tc := range cases {
		name, args, ok := parseCommand(tc.text)
		if name != tc.name || args != tc.args || ok != tc.ok {
			t.Errorf("parseCommand(%q) = %q,%q,%v want %q,%q,%v", tc.text, name, args, ok, tc.name, tc.args, tc.ok)
		}
	}
}

func TestSessionLink(t *testing.T) {
	got := sessionLink("ses_1", "/tmp/my dir")
	want := "topencode://session/ses_1?cwd=%2Ftmp%2Fmy+dir"
	if got != want {
		t.Fatalf("sessionLink = %q want %q", got, want)
	}
}

func TestCommandCompletions(t *testing.T) {
	got := commandCompletions("/us", []string{"usage", "users", "compact"})
	if len(got) != 2 || got[0].Name != "usage" || got[1].Name != "users" {
		t.Fatalf("completions = %v", got)
	}
	if got := commandCompletions("hello", nil); got != nil {
		t.Fatalf("plain draft completions = %v", got)
	}
	if got := commandCompletions("/usage now", nil); got != nil {
		t.Fatalf("draft with args completions = %v", got)
	}
}

func TestUsageText(t *testing.T) {
	app := testApp()
	app.cwd = "/tmp/ws"
	app.setSession("ses_1")
	app.model.Model = "opencode-go/free"
	app.model.Mode = "build"
	app.model.ContextUsed = 12000
	app.model.ContextSize = 200000
	text := app.usageText(true)
	for _, want := range []string{"ses_1", "opencode-go/free", "6%"} {
		if !strings.Contains(text, want) {
			t.Fatalf("usageText missing %q:\n%s", want, text)
		}
	}
}

func TestExportTranscript(t *testing.T) {
	dir := t.TempDir()
	app := testApp()
	app.cwd = dir
	app.model.Title = "My session"
	app.model.Entries = []Entry{
		{Kind: EntryUser, Text: "hello agent"},
		{Kind: EntryReply, Text: "hello human"},
	}
	if err := app.runLocal("export", "out.md"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "out.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# My session") || !strings.Contains(string(data), "hello human") {
		t.Fatalf("export content:\n%s", data)
	}
	if err := app.runLocal("export", "../evil.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.md")); !os.IsNotExist(err) {
		t.Fatal("export escaped the workspace")
	}
}

func TestShellCommand(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	if err := app.runLocal("shell", "echo hello-term"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		text := ""
		for _, e := range app.model.Entries {
			if e.Kind == EntryCommand {
				text = e.Text
			}
		}
		app.mu.Unlock()
		if strings.Contains(text, "hello-term") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("shell output never arrived")
}

func TestDiffCard(t *testing.T) {
	app := testApp()
	app.model.Entries = []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "c1", DiffPath: "a.txt", Diff: "+hi\n"}},
	}
	if err := app.runLocal("diff", ""); err != nil {
		t.Fatal(err)
	}
	last := app.model.Entries[len(app.model.Entries)-1]
	if last.Kind != EntryCommand || len(last.Diffs) != 1 || last.Diffs[0].Path != "a.txt" {
		t.Fatalf("diff card = %+v", last)
	}
}

func TestDiffCardCreatedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := testApp()
	app.cwd = dir
	app.model.Entries = []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "c1", DiffPath: filepath.Join(dir, "new.txt"), Output: "Created file successfully: new.txt"}},
	}
	if err := app.runLocal("diff", ""); err != nil {
		t.Fatal(err)
	}
	last := app.model.Entries[len(app.model.Entries)-1]
	if last.Kind != EntryCommand || len(last.Diffs) != 1 || last.Diffs[0].Text != "+one\n+two\n" {
		t.Fatalf("created diff card = %+v", last)
	}
}

func TestClearAndNew(t *testing.T) {
	app := testApp()
	app.setSession("ses_9")
	app.model.Entries = []Entry{{Kind: EntryUser, Text: "x"}}
	if err := app.runLocal("clear", ""); err != nil {
		t.Fatal(err)
	}
	if len(app.model.Entries) != 0 {
		t.Fatal("clear kept entries")
	}
	app.model.Entries = []Entry{{Kind: EntryUser, Text: "x"}}
	if err := app.runLocal("new", ""); err != nil {
		t.Fatal(err)
	}
	if len(app.model.Entries) != 0 || app.getSession() != "" {
		t.Fatal("new kept entries or session")
	}
}

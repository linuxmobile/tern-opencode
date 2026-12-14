package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	server "github.com/linuxmobile/tern-opencode/internal/server"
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
		{"/compact", "compact", "", true},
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

func TestCompactCommand(t *testing.T) {
	done := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"msg_c1","type":"compaction","delivery":"steer"}}`)
		select {
		case done <- r.Method + " " + r.URL.Path:
		default:
		}
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	if err := app.runLocal("compact", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got != "POST /api/session/ses_1/compact" {
			t.Fatalf("compact request = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("compact request never arrived")
	}

	fresh := testApp()
	if err := fresh.runLocal("compact", ""); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range fresh.model.Entries {
		if e.Kind == EntryNotice && strings.Contains(e.Text, "/compact: no session yet") {
			found = true
		}
	}
	if !found {
		t.Fatalf("entries = %+v", fresh.model.Entries)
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
	app := testApp()
	app.model.Entries = []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "c1", DiffPath: "new.txt", InputContent: "one\ntwo\n", Output: "Created file successfully: new.txt"}},
	}
	if err := app.runLocal("diff", ""); err != nil {
		t.Fatal(err)
	}
	last := app.model.Entries[len(app.model.Entries)-1]
	want := "@@ -0,0 +1,2 @@\n+one\n+two\n"
	if last.Kind != EntryCommand || len(last.Diffs) != 1 || last.Diffs[0].Text != want {
		t.Fatalf("created diff card = %+v, want diff %q", last, want)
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

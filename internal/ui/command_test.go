package ui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
		{"/agent", "agent", "", true},
		{"/agent plan", "agent", "plan", true},
		{"/reload", "reload", "", true},
		{"/btw hi there", "btw", "hi there", true},
		{"/cd sub", "cd", "sub", true},
		{"/open", "open", "", true},
		{"/mcp", "mcp", "", true},
		{"/connect", "connect", "", true},
		{"/login", "login", "", true},
		{"/feedback", "feedback", "", true},
		{"/terminal", "terminal", "", true},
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
	all := commandCompletions("/", []string{"init", "poster-redesign"})
	found := false
	for _, h := range all {
		if h.Name == "poster-redesign" {
			found = true
		}
	}
	if !found {
		t.Fatalf("server command missing from bare-slash completions: %v", all)
	}
	if all[0].Name != "init" {
		t.Fatalf("bare-slash completions start with %q, want the server's commands first", all[0].Name)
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

func TestServerCommand(t *testing.T) {
	app := testApp()
	app.svcMode = true
	app.model.Commands = []string{"init", "deploy", "git/commit"}
	cases := []struct {
		text string
		name string
		args string
		ok   bool
	}{
		{"/init do it", "init", "do it", true},
		{"/INIT", "init", "", true},
		{"/deploy now please", "deploy", "now please", true},
		{"/git/commit fix it", "git/commit", "fix it", true},
		{"/unknown x", "", "", false},
		{"/path/to/file", "", "", false},
		{"hello", "", "", false},
	}
	for _, tc := range cases {
		name, args, ok := app.serverCommand(tc.text)
		if name != tc.name || args != tc.args || ok != tc.ok {
			t.Errorf("serverCommand(%q) = %q,%q,%v want %q,%q,%v", tc.text, name, args, ok, tc.name, tc.args, tc.ok)
		}
	}
	app.svcMode = false
	if _, _, ok := app.serverCommand("/init"); ok {
		t.Error("serverCommand matched outside service mode")
	}
}

func TestMergeCommandNames(t *testing.T) {
	got := mergeCommandNames([]catalogCommand{{Name: "deploy"}, {Name: "/init"}, {Name: ""}, {Name: "DEPLOY"}})
	want := []string{"init", "review", "goal", "automation", "deploy"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("mergeCommandNames = %v want %v", got, want)
	}
}

func TestSubmitServerCommand(t *testing.T) {
	hit := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/command"):
			body, _ := io.ReadAll(r.Body)
			select {
			case hit <- string(body):
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/status":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{}}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.sendable = true
	app.model.Commands = []string{"init"}
	app.pending = []stagedAttachment{{Name: "pasted-image-1.png", Mime: "image/png", Data: []byte{1}}}
	app.model.SetDraft("/init @pasted-image-1.png")
	if err := app.submit(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-hit:
		var body struct {
			Name  string `json:"name"`
			Text  string `json:"text"`
			Files []struct {
				URI  string `json:"uri"`
				Name string `json:"name"`
			} `json:"files"`
		}
		if err := json.Unmarshal([]byte(got), &body); err != nil {
			t.Fatal(err)
		}
		if body.Name != "init" || body.Text != "@pasted-image-1.png" {
			t.Fatalf("command body name/text = %q %q", body.Name, body.Text)
		}
		if len(body.Files) != 1 || body.Files[0].Name != "pasted-image-1.png" || body.Files[0].URI != "data:image/png;base64,AQ==" {
			t.Fatalf("files = %+v", body.Files)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command request never arrived")
	}
	if len(app.pending) != 0 {
		t.Fatalf("pending not drained: %+v", app.pending)
	}
}

func TestAgentCommand(t *testing.T) {
	app := testApp()
	app.model.Mode = "build"
	app.model.ModeOpts = []configChoice{{Value: "build"}, {Value: "plan"}}
	if err := app.runLocal("agent", ""); err != nil {
		t.Fatal(err)
	}
	if app.model.Mode != "plan" {
		t.Fatalf("mode after /agent = %q, want plan (cycled)", app.model.Mode)
	}
	if err := app.runLocal("agent", "build"); err != nil {
		t.Fatal(err)
	}
	if app.model.Mode != "build" {
		t.Fatalf("mode after /agent build = %q", app.model.Mode)
	}
}

func TestModelCommandOpensPicker(t *testing.T) {
	app := testApp()
	app.model.Model = "p/m1"
	app.model.ModelOpts = []configChoice{{Value: "p/m1", Label: "M1"}}
	if err := app.runLocal("model", ""); err != nil {
		t.Fatal(err)
	}
	if app.modelPicker == nil {
		t.Fatal("/model without args did not open the picker")
	}
}

func TestReloadCommand(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.catalogDone = true
	if err := app.runLocal("reload", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		found := false
		app.mu.Lock()
		for _, e := range app.model.Entries {
			if e.Kind == EntryNotice && strings.Contains(e.Text, "Reloading") {
				found = true
			}
		}
		app.mu.Unlock()
		if found {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("reload notice never appeared")
}

func TestRenameCommand(t *testing.T) {
	hit := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case hit <- r.Method + " " + r.URL.Path + " " + string(body):
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	if err := app.runLocal("rename", "New Name"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-hit:
		if got != `PATCH /api/session/ses_1 {"title":"New Name"}` {
			t.Fatalf("rename request = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("rename request never arrived")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		title := app.model.Title
		app.mu.Unlock()
		if title == "New Name" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("model title = %q", app.model.Title)
}

func TestForkCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/fork"):
			_, _ = io.WriteString(w, `{"data":{"id":"ses_2"}}`)
		case strings.HasSuffix(r.URL.Path, "/message"):
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","type":"user","time":{"created":100},"text":"hi"}]}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"id":"ses_2","time":{"created":1},"tokens":{}}}`)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	if err := app.runLocal("fork", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if app.getSession() == "ses_2" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("session after fork = %q", app.getSession())
}

func TestUndoCommand(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/revert/stage"):
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, `{"data":{"messageID":"m1","files":[]}}`)
		case strings.HasSuffix(r.URL.Path, "/revert/commit"):
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/message"):
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","type":"user","time":{"created":100},"text":"hi"},{"id":"m2","type":"assistant","time":{"created":200}}]}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"id":"ses_1","time":{"created":1},"tokens":{}}}`)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	if err := app.runLocal("undo", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		seen := append([]string{}, paths...)
		mu.Unlock()
		stage, commit := -1, -1
		for i, p := range seen {
			if strings.HasSuffix(p, "/revert/stage") {
				stage = i
			}
			if strings.HasSuffix(p, "/revert/commit") {
				commit = i
			}
		}
		if stage >= 0 && commit > stage {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("requests = %v", paths)
}

func TestBtwCommand(t *testing.T) {
	promptHit := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case promptHit <- string(body):
		default:
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"text":"PLUM"}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	if err := app.runLocal("btw", "say the word"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-promptHit:
		if !strings.Contains(got, "say the word") {
			t.Fatalf("generate prompt = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("generate request never arrived")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		found := false
		app.mu.Lock()
		for _, e := range app.model.Entries {
			if e.Kind == EntryCommand && e.Title == "/btw" && e.Text == "PLUM" {
				found = true
			}
		}
		app.mu.Unlock()
		if found {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("btw card never appeared")
}

func TestExportJSON(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"m1","type":"user","time":{"created":100},"text":"hello"}]}`)
	}))
	defer srv.Close()

	app := testApp()
	app.cwd = dir
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	if err := app.runLocal("export", "out.json"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "out.json")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), `"hello"`) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("export json not written to %s", path)
}

func TestMcpCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/mcp" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"name":"fake","status":{"status":"failed","error":"boom"}},{"name":"ok","status":{"status":"connected"}}]}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	if err := app.runLocal("mcp", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		text := ""
		for _, e := range app.model.Entries {
			if e.Kind == EntryCommand && e.Title == "/mcp" {
				text = e.Text
			}
		}
		app.mu.Unlock()
		if strings.Contains(text, "fake — failed (boom)") && strings.Contains(text, "ok — connected") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("mcp card never appeared")
}

func TestCdCommand(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	app := testApp()
	app.cwd = root
	app.setSession("ses_1")
	app.model.Entries = []Entry{{Kind: EntryUser, Text: "x"}}

	if err := app.runLocal("cd", ""); err != nil {
		t.Fatal(err)
	}
	if err := app.runLocal("cd", "missing-dir"); err != nil {
		t.Fatal(err)
	}
	if app.cwd != root {
		t.Fatalf("cwd after failed cd = %q", app.cwd)
	}
	if err := app.runLocal("cd", "sub"); err != nil {
		t.Fatal(err)
	}
	if app.cwd != sub {
		t.Fatalf("cwd = %q want %q", app.cwd, sub)
	}
	if app.getSession() != "" {
		t.Fatalf("session after cd = %q", app.getSession())
	}
	app.mu.Lock()
	users := 0
	for _, e := range app.model.Entries {
		if e.Kind == EntryUser {
			users++
		}
	}
	app.mu.Unlock()
	if users != 0 {
		t.Fatalf("user entries after cd = %d, want cleared", users)
	}
}

func TestInfoCommands(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	cases := []struct{ name, want string }{
		{"connect", "opencode auth login"},
		{"login", "opencode auth login"},
		{"feedback", "github.com/anomalyco/opencode/issues"},
	}
	for _, tc := range cases {
		if err := app.runLocal(tc.name, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.runLocal("terminal", ""); err != nil {
		t.Fatal(err)
	}
	texts := ""
	for _, e := range app.model.Entries {
		texts += e.Title + e.Text + "\n"
	}
	for _, tc := range cases {
		if !strings.Contains(texts, tc.want) {
			t.Errorf("%s card missing %q in %q", tc.name, tc.want, texts)
		}
	}
	if !strings.Contains(texts, "!command") {
		t.Errorf("terminal notice missing !command hint in %q", texts)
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

func TestTailBufferKeepsTail(t *testing.T) {
	b := &tailBuffer{max: 8}
	_, _ = b.Write([]byte("0123456789"))
	_, _ = b.Write([]byte("abcdef"))
	s, trunc := b.tail()
	if !trunc || s != "89abcdef" {
		t.Fatalf("tail = %q trunc=%v", s, trunc)
	}
	_, _ = b.Write([]byte(strings.Repeat("x", 100)))
	s, _ = b.tail()
	if len(s) != 8 {
		t.Fatalf("tail len = %d", len(s))
	}
}

func TestChangeDirResetsWorkspaceState(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	next := t.TempDir()
	app.model.Entries = []Entry{{Kind: EntryUser, Text: "x"}}
	app.model.Skills = []skillEntry{{ID: "s"}}
	app.catalogDone = true
	if err := app.runLocal("cd", next); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	gotCwd, done := app.cwd, app.catalogDone
	users := 0
	for _, e := range app.model.Entries {
		if e.Kind == EntryUser {
			users++
		}
	}
	skills := len(app.model.Skills)
	app.mu.Unlock()
	if gotCwd != next || done || users != 0 || skills != 0 {
		t.Fatalf("cwd=%s catalogDone=%v users=%d skills=%d", gotCwd, done, users, skills)
	}
}

func TestServerCommandKeepsCatalogCase(t *testing.T) {
	app := testApp()
	app.svcMode = true
	app.model.Commands = []string{"Deploy"}
	app.mu.Lock()
	name, args, ok := app.serverCommand("/deploy production")
	app.mu.Unlock()
	if !ok || name != "Deploy" || args != "production" {
		t.Fatalf("serverCommand = %q %q %v", name, args, ok)
	}
}

func TestReconnectResyncFinishesStuckTurn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"ses_1","time":{"busy":10,"idle":20}}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.mu.Lock()
	app.prompting = true
	app.model.Working = true
	app.mu.Unlock()

	app.resyncAfterReconnect()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		prompting := app.prompting
		app.mu.Unlock()
		if !prompting {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.prompting || app.model.Working {
		t.Fatalf("prompting=%v working=%v after resync", app.prompting, app.model.Working)
	}
}

func TestReconnectResyncIgnoresBusySession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"ses_1","time":{"busy":30,"idle":20}}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.mu.Lock()
	app.prompting = true
	app.mu.Unlock()

	app.resyncAfterReconnect()
	time.Sleep(100 * time.Millisecond)
	app.mu.Lock()
	defer app.mu.Unlock()
	if !app.prompting {
		t.Fatal("a busy session must stay prompting")
	}
}

func TestSkillsCommandListsSkills(t *testing.T) {
	app := testApp()
	app.model.Skills = []skillEntry{{ID: "react", Desc: "React best practices"}}
	if err := app.runLocal("skills", ""); err != nil {
		t.Fatal(err)
	}
	var card *Entry
	for i := len(app.model.Entries) - 1; i >= 0; i-- {
		if app.model.Entries[i].Kind == EntryCommand {
			card = &app.model.Entries[i]
			break
		}
	}
	if card == nil || !strings.Contains(card.Text, "/react") || !strings.Contains(card.Text, "React best practices") {
		t.Fatalf("card = %+v", card)
	}
}

func TestPumpQueueWaitsForIdle(t *testing.T) {
	var mu sync.Mutex
	polls := 0
	posted := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/session/"):
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if n <= 3 {
				_, _ = io.WriteString(w, `{"data":{"id":"ses_1","time":{"busy":30,"idle":20}}}`)
			} else {
				_, _ = io.WriteString(w, `{"data":{"id":"ses_1","time":{"busy":10,"idle":20}}}`)
			}
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/prompt"):
			select {
			case posted <- r.URL.Path:
			default:
			}
			_, _ = io.WriteString(w, `{"data":{}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.queue = []queuedPrompt{{text: "next", entryID: "queued-1"}}
	app.pumpQueue("ses_1")

	select {
	case p := <-posted:
		t.Fatalf("prompt sent while busy: %s", p)
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case p := <-posted:
		if p != "/api/session/ses_1/prompt" {
			t.Fatalf("posted %s", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued prompt never sent after the session went idle")
	}
}

func TestReconnectRefetchesPendingRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/session/ses_1/permission":
			_, _ = io.WriteString(w, `{"data":[{"id":"per_1","sessionID":"ses_1","action":"bash","resources":["ls"],"source":{"id":"call_1"}}]}`)
		case "/api/session/ses_1/form":
			_, _ = io.WriteString(w, `{"data":[{"id":"frm_1","sessionID":"ses_1","title":"Pick","fields":[{"key":"q0","title":"Tea?","type":"string","options":[{"value":"tea","label":"tea"}]}]}]}`)
		default:
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.resyncAfterReconnect()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		gotPerm, gotForm := len(app.approvals), len(app.questions)
		app.mu.Unlock()
		if gotPerm == 1 && gotForm == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	t.Fatalf("approvals=%d questions=%d after resync", len(app.approvals), len(app.questions))
}

func TestEnsureSessionCreatesOnce(t *testing.T) {
	var mu sync.Mutex
	creates := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/session" {
			mu.Lock()
			creates++
			mu.Unlock()
			time.Sleep(50 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"ses_1"}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.cwd = t.TempDir()

	var wg sync.WaitGroup
	ids := make([]string, 2)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i], _ = app.ensureSession(context.Background(), nil)
		}(i)
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 {
		t.Fatalf("session created %d times", creates)
	}
	if ids[0] != "ses_1" || ids[1] != "ses_1" {
		t.Fatalf("ids = %v", ids)
	}
}

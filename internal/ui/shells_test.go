package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	server "github.com/linuxmobile/tern-opencode/internal/server"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestShellEventsTrackRunning(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.setSession("ses_1")
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "call_1", Tool: &Tool{
		ID: "call_1", Name: "bash", Status: "completed", ShellID: "sh_1", ShellRunning: true,
	}}}

	app.applyServiceEvent(svcEvent("shell.created", `{"info":{"id":"sh_1","status":"running","command":"cargo build","cwd":"/ws","pid":42,"metadata":{"sessionID":"ses_1"},"time":{"started":100}}}`))
	if sh := app.model.shellByID("sh_1"); sh == nil || !sh.running() || sh.Command != "cargo build" || sh.PID != 42 {
		t.Fatalf("created shell = %+v", sh)
	}
	if running := app.model.runningShells(); len(running) != 1 {
		t.Fatalf("running = %d, want 1", len(running))
	}

	app.applyServiceEvent(svcEvent("shell.created", `{"info":{"id":"sh_2","status":"running","command":"elsewhere","cwd":"/other","time":{"started":100}}}`))
	if app.model.shellByID("sh_2") != nil {
		t.Fatal("shell from another directory tracked")
	}

	app.applyServiceEvent(svcEvent("shell.exited", `{"id":"sh_1","exit":0,"status":"exited"}`))
	if sh := app.model.shellByID("sh_1"); sh == nil || sh.running() || !sh.HasExit {
		t.Fatalf("exited shell = %+v", sh)
	}
	if app.model.Entries[0].Tool.ShellRunning {
		t.Fatal("tool still running after shell exit")
	}
	if running := app.model.runningShells(); len(running) != 0 {
		t.Fatalf("running after exit = %d", len(running))
	}

	app.applyShellEvent(svcEvent("shell.deleted", `{"id":"sh_1"}`))
	if sh := app.model.shellByID("sh_1"); sh == nil || !sh.OutputGone {
		t.Fatalf("referenced shell after delete = %+v", sh)
	}
	app.model.putShell(&shellEntry{ID: "sh_3", Status: "exited"})
	app.applyShellEvent(svcEvent("shell.deleted", `{"id":"sh_3"}`))
	if app.model.shellByID("sh_3") != nil {
		t.Fatal("unreferenced shell not dropped")
	}
}

func TestShellSessionEvents(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.setSession("ses_1")

	app.applyServiceEvent(svcEvent("session.shell.started", `{"sessionID":"ses_1","shell":{"id":"sh_2","status":"running","command":"npm run dev","cwd":"/ws","metadata":{},"time":{"started":5}}}`))
	sh := app.model.shellByID("sh_2")
	if sh == nil || !sh.running() || sh.Command != "npm run dev" {
		t.Fatalf("started = %+v", sh)
	}
	app.applyServiceEvent(svcEvent("session.shell.ended", `{"sessionID":"ses_1","shell":{"id":"sh_2","status":"exited","command":"npm run dev","cwd":"/ws","exit":0,"metadata":{},"time":{"started":5,"completed":9}},"output":{"output":"ready\n","cursor":6,"size":6,"truncated":false}}`))
	if sh := app.model.shellByID("sh_2"); sh == nil || sh.running() || sh.Output != "ready\n" || sh.Cursor != 6 {
		t.Fatalf("ended = %+v", sh)
	}
}

func TestShellsFromOtherSessionsIgnored(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.setSession("ses_parent")

	// A subagent child's shell in the same directory is not this pane's.
	app.applyServiceEvent(svcEvent("shell.created", `{"info":{"id":"sh_child","status":"running","command":"cargo check","cwd":"/ws","metadata":{"sessionID":"ses_child"},"time":{"started":100}}}`))
	if app.model.shellByID("sh_child") != nil {
		t.Fatal("child session shell tracked")
	}
	app.applyServiceEvent(svcEvent("session.shell.started", `{"sessionID":"ses_child","shell":{"id":"sh_child2","status":"running","command":"make","cwd":"/ws","metadata":{},"time":{"started":100}}}`))
	if app.model.shellByID("sh_child2") != nil {
		t.Fatal("child session shell started tracked")
	}
	if shellsMenu(&app.model, handlers{}) != nil {
		t.Fatal("chip shown for another session's shells")
	}

	// A shell a tool here references stays owned whatever its record says.
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "call_1", Tool: &Tool{
		ID: "call_1", Name: "bash", Status: "completed", ShellID: "sh_ref", ShellRunning: true,
	}}}
	app.applyServiceEvent(svcEvent("shell.created", `{"info":{"id":"sh_ref","status":"running","command":"dev server","cwd":"/ws","metadata":{"sessionID":"ses_child"},"time":{"started":100}}}`))
	if sh := app.model.shellByID("sh_ref"); sh == nil || !sh.running() {
		t.Fatalf("referenced shell = %+v, want tracked running", sh)
	}
}

func TestShellToolChip(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.setSession("ses_1")
	app.svcMode = true
	app.toolInputs = map[string]string{}

	app.applyServiceEvent(svcEvent("session.tool.called", `{"sessionID":"ses_1","id":"call_1","input":{"command":"cargo build --release"}}`))
	app.applyServiceEvent(svcEvent("session.tool.success", `{"sessionID":"ses_1","id":"call_1","content":[{"type":"text","text":"Command moved to the background (shell ID: sh_1)."}],"metadata":{"status":"running","shellID":"sh_1","pid":77}}`))

	tool := findToolIn(&app.model, "call_1")
	if tool == nil || !tool.ShellRunning || tool.ShellID != "sh_1" || tool.ShellPID != 77 {
		t.Fatalf("tool = %+v", tool)
	}
	node := shellsMenu(&app.model, handlers{})
	menu, ok := node.(ui.Menu)
	if !ok {
		t.Fatalf("menu = %T, want ui.Menu", node)
	}
	if menu.Text != "1 shell" || len(menu.Items) != 1 {
		t.Fatalf("menu = %+v", menu)
	}
	if toolElement(tool, handlers{}, true).(ui.Tool).Status != ui.Running {
		t.Fatal("running shell tool not drawn as running")
	}
}

func TestShellMenuOpensDetail(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "sleep 9", Status: "running", PID: 5})
	app.shellsOpen = true
	app.shellsActive = "sh_1"

	app.menuActivate()

	if app.shellDetail != "sh_1" || app.shellsOpen {
		t.Fatalf("detail=%q open=%v", app.shellDetail, app.shellsOpen)
	}
	node := app.detailNodeLocked()
	ov, ok := node.(ui.Overlay)
	if !ok || ov.Key != "shell-detail" {
		t.Fatalf("overlay = %T %+v", node, node)
	}

	app.closeShellDetail()
	if app.shellDetail != "" {
		t.Fatal("detail not closed")
	}
}

func TestShellSnapshotTool(t *testing.T) {
	var m Model
	msgs := []server.Message{{
		ID:   "msg_1",
		Type: "assistant",
		Time: struct {
			Created   int64 `json:"created"`
			Completed int64 `json:"completed"`
		}{Created: 1},
		Content: []server.Part{{
			Type: "tool",
			ID:   "call_1",
			Name: "bash",
			State: &server.ToolPartState{
				Status:   "completed",
				Input:    json.RawMessage(`{"command":"make"}`),
				Metadata: json.RawMessage(`{"status":"running","shellID":"sh_9","pid":7}`),
			},
		}},
	}}
	buildSnapshot(&m, msgs)
	if len(m.Entries) != 1 || m.Entries[0].Tool == nil {
		t.Fatalf("entries = %+v", m.Entries)
	}
	tool := m.Entries[0].Tool
	if !tool.ShellRunning || tool.ShellID != "sh_9" || tool.ShellPID != 7 {
		t.Fatalf("tool = %+v", tool)
	}
	if sh := m.shellByID("sh_9"); sh == nil || !sh.running() {
		t.Fatalf("shell = %+v", sh)
	}
}

func TestShellSnapshotToolExitedMerges(t *testing.T) {
	var m Model
	msgs := []server.Message{{
		ID:   "msg_1",
		Type: "assistant",
		Content: []server.Part{{
			Type: "tool",
			ID:   "call_1",
			Name: "bash",
			State: &server.ToolPartState{
				Status:   "completed",
				Input:    json.RawMessage(`{"command":"make"}`),
				Metadata: json.RawMessage(`{"status":"completed","shellID":"sh_done"}`),
			},
		}},
	}}
	buildSnapshot(&m, msgs)
	tool := m.Entries[0].Tool
	if tool.ShellRunning || tool.ShellID != "sh_done" {
		t.Fatalf("tool = %+v", tool)
	}
	if sh := m.shellByID("sh_done"); sh == nil || sh.running() || sh.Command != "make" {
		t.Fatalf("shell = %+v", sh)
	}
	var dst Model
	dst.mergeShells(&m)
	if sh := dst.shellByID("sh_done"); sh == nil || sh.running() {
		t.Fatalf("merged shell = %+v", sh)
	}
}

func TestShellOutputCapture(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			pages++
			_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"output":"abcd","cursor":4,"size":8,"truncated":true}}`)
			return
		}
		_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"output":"efgh","cursor":8,"size":8,"truncated":false}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "make", Status: "exited"})

	app.captureShellOutput("sh_1")

	sh := app.model.shellByID("sh_1")
	if sh.Output != "abcdefgh" || sh.Cursor != 8 || sh.Size != 8 {
		t.Fatalf("shell = %+v", sh)
	}
	if pages != 1 {
		t.Fatalf("first-page requests = %d", pages)
	}
}

func TestShellFollowStopsOnExit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"output":"done\n","cursor":5,"size":5,"truncated":false}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.cwd = "/ws"
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "make", Status: "exited"})
	app.shellDetail = "sh_1"

	done := make(chan struct{})
	go func() { app.followShellOutput("sh_1"); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("follow did not stop after exit")
	}
	if sh := app.model.shellByID("sh_1"); sh.Output != "done\n" || sh.Cursor != 5 {
		t.Fatalf("shell = %+v", sh)
	}
}

func TestShellStopKillsAndKeepsOutput(t *testing.T) {
	deleted := make(chan struct{}, 1)
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			deleted <- struct{}{}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"output":"partial\n","cursor":8,"size":8,"truncated":false}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.cwd = "/ws"
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "sleep 9", Status: "running"})
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "call_1", Tool: &Tool{
		ID: "call_1", ShellID: "sh_1", ShellRunning: true,
	}}}

	app.stopShell("sh_1")
	select {
	case <-deleted:
	case <-time.After(2 * time.Second):
		t.Fatal("shell not killed")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		app.mu.Lock()
		sh := app.model.shellByID("sh_1")
		status, output, hasExit, meta := "", "", false, ""
		if sh != nil {
			status, output, hasExit, meta = sh.Status, sh.Output, sh.HasExit, shellMeta(sh)
		}
		toolRunning := app.model.Entries[0].Tool.ShellRunning
		app.mu.Unlock()
		if status == "killed" {
			if gotMethod != http.MethodDelete {
				t.Fatalf("method = %q", gotMethod)
			}
			if !strings.Contains(output, "partial") {
				t.Fatalf("output = %q", output)
			}
			if hasExit || strings.Contains(meta, "exit") {
				t.Fatalf("killed shell reports exit: %q", meta)
			}
			if toolRunning {
				t.Fatal("tool still marked running after kill")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("status = %q", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShellStopFailureKeepsRunning(t *testing.T) {
	ctx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"output":"","cursor":0,"size":0,"truncated":false}}`)
	}))
	defer ctx.Close()

	app := testApp()
	app.cwd = "/ws"
	app.svc = &server.Client{Base: ctx.URL, Username: "opencode", Password: "pw", HTTP: ctx.Client()}
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "sleep 9", Status: "running"})
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "call_1", Tool: &Tool{
		ID: "call_1", ShellID: "sh_1", ShellRunning: true,
	}}}

	app.stopShell("sh_1")
	deadline := time.Now().Add(2 * time.Second)
	for {
		app.mu.Lock()
		sh := app.model.shellByID("sh_1")
		running := sh != nil && sh.running()
		toolRunning := app.model.Entries[0].Tool.ShellRunning
		noticed := false
		for _, e := range app.model.Entries {
			if e.Kind == EntryNotice && strings.Contains(e.Text, "Could not stop") {
				noticed = true
			}
		}
		app.mu.Unlock()
		if noticed {
			if !running || !toolRunning {
				t.Fatalf("failed kill settled shell: running=%v tool=%v", running, toolRunning)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no failure notice")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShellEndedOutsideCwdIgnored(t *testing.T) {
	app := testApp()
	app.cwd = "/ws"
	app.applyServiceEvent(svcEvent("session.shell.ended", `{"sessionID":"ses_1","shell":{"id":"sh_other","status":"exited","command":"make","cwd":"/elsewhere","metadata":{},"time":{"started":5,"completed":9}},"output":{"output":"x","cursor":1,"size":1,"truncated":false}}`))
	if app.model.shellByID("sh_other") != nil {
		t.Fatal("ended shell from another directory tracked")
	}
}

func TestRefreshShellsReconciles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/shell/sh_kept":
			_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"id":"sh_kept","status":"running","command":"kept","cwd":"/ws","metadata":{},"time":{"started":100}}}`)
		case "/api/shell/sh_dead", "/api/shell/sh_recent":
			_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":{"id":"sh_dead","status":"exited","command":"dead","cwd":"/ws","metadata":{},"time":{"started":100,"completed":200}}}`)
		default:
			_, _ = io.WriteString(w, `{"location":{"directory":"/ws"},"data":[{"id":"sh_live","status":"running","command":"live","cwd":"/ws","metadata":{},"time":{"started":100}}]}`)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.cwd = "/ws"
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	recent := time.Now().UnixMilli() - 500
	app.model.putShell(&shellEntry{ID: "sh_live", Status: "running", StartedMs: 100})
	app.model.putShell(&shellEntry{ID: "sh_kept", Status: "running", StartedMs: 100})
	app.model.putShell(&shellEntry{ID: "sh_dead", Status: "running", StartedMs: 100})
	app.model.putShell(&shellEntry{ID: "sh_recent", Status: "running", StartedMs: recent})
	app.model.Entries = []Entry{
		{Kind: EntryTool, ID: "call_dead", Tool: &Tool{ID: "call_dead", ShellID: "sh_dead", ShellRunning: true}},
		{Kind: EntryTool, ID: "call_recent", Tool: &Tool{ID: "call_recent", ShellID: "sh_recent", ShellRunning: true}},
	}

	app.refreshShells()

	if sh := app.model.shellByID("sh_live"); sh == nil || !sh.running() {
		t.Fatalf("live = %+v", sh)
	}
	if sh := app.model.shellByID("sh_kept"); sh == nil || !sh.running() {
		t.Fatalf("kept = %+v", sh)
	}
	if sh := app.model.shellByID("sh_dead"); sh == nil || sh.running() {
		t.Fatalf("dead = %+v", sh)
	}
	if sh := app.model.shellByID("sh_recent"); sh == nil || !sh.running() {
		t.Fatalf("recent = %+v", sh)
	}
	if app.model.Entries[0].Tool.ShellRunning {
		t.Fatal("dead shell tool still running")
	}
	if !app.model.Entries[1].Tool.ShellRunning {
		t.Fatal("recent shell tool settled too early")
	}
}

func TestShellToolActionsRoute(t *testing.T) {
	var opened, stopped string
	h := handlers{
		approve:   func(string, string, string) {},
		openShell: func(id string) { opened = id },
		stopShell: func(id string) { stopped = id },
	}
	el := toolElement(&Tool{ID: "c1", Name: "bash", Status: "completed", ShellID: "sh_1", ShellRunning: true}, h, true)
	tool, ok := el.(ui.Tool)
	if !ok {
		t.Fatalf("element = %T", el)
	}
	tool.OnActivate(&tern.Activate{Item: "shell"})
	tool.OnActivate(&tern.Activate{Item: "stop-shell"})
	if opened != "sh_1" || stopped != "sh_1" {
		t.Fatalf("opened=%q stopped=%q", opened, stopped)
	}
	if shellsMenu(&Model{}, handlers{}) != nil {
		t.Fatal("empty shells must render no chip")
	}
}

func TestShellMenuSettlesActive(t *testing.T) {
	m := &Model{}
	m.putShell(&shellEntry{ID: "sh_dead", Status: "exited"})
	m.putShell(&shellEntry{ID: "sh_live", Status: "running"})
	app := testApp()
	app.model = *m
	app.shellsOpen = true
	app.shellsActive = "sh_dead"

	app.settleShellMenuLocked()
	if app.shellsActive != "sh_live" {
		t.Fatalf("active = %q, want sh_live", app.shellsActive)
	}
	app.model.dropShell("sh_live")
	app.settleShellMenuLocked()
	if app.shellsOpen {
		t.Fatal("menu stayed open with no running shells")
	}
}

func TestShellOutputGoneKeepsCommand(t *testing.T) {
	app := testApp()
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "call_1", Tool: &Tool{ID: "call_1", ShellID: "sh_1", Status: "completed"}}}
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "make", Status: "exited", Output: "kept"})

	app.applyShellEvent(svcEvent("shell.deleted", `{"id":"sh_1"}`))

	sh := app.model.shellByID("sh_1")
	if sh == nil || !sh.OutputGone || sh.Output != "kept" {
		t.Fatalf("shell = %+v", sh)
	}
}

func TestShellDetailNote(t *testing.T) {
	app := testApp()
	app.model.putShell(&shellEntry{ID: "sh_1", Command: "sleep 9", Status: "running", PID: 5, StartedMs: time.Now().Add(-3 * time.Second).UnixMilli()})
	app.shellDetail = "sh_1"
	node := app.detailNodeLocked()
	ov, ok := node.(ui.Overlay)
	if !ok {
		t.Fatalf("node = %T", node)
	}
	if ov.Meta.IsZero() || !strings.Contains(ov.Meta.String(), "running") || !strings.Contains(ov.Meta.String(), "pid 5") {
		t.Fatalf("meta = %#v", ov.Meta)
	}
	app.model.Shells["sh_1"].Output = "hello\n"
	node = app.detailNodeLocked()
	if !strings.Contains(ovText(node), "hello") {
		t.Fatalf("output missing: %s", ovText(node))
	}
}

func ovText(node interface{}) string {
	var walk func(v any, b *strings.Builder)
	walk = func(v any, b *strings.Builder) {
		switch n := v.(type) {
		case ui.Ansi:
			b.WriteString(n.Text)
		case ui.Text:
			b.WriteString(n.Text)
		case ui.Code:
			b.WriteString(n.Text)
		case ui.Overlay:
			b.WriteString(n.Head.String())
			for _, c := range n.Children {
				walk(c, b)
			}
		case ui.Scroll:
			for _, c := range n.Children {
				walk(c, b)
			}
		case ui.Row:
			for _, c := range n.Children {
				walk(c, b)
			}
		}
	}
	var b strings.Builder
	walk(node, &b)
	return b.String()
}

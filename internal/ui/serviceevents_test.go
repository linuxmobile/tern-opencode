package ui

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	server "github.com/linuxmobile/tern-opencode/internal/server"
)

func svcEvent(typ, data string) server.Event {
	return server.Event{Type: typ, Data: json.RawMessage(data)}
}

func TestServiceTextAndToolEvents(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.toolInputs = map[string]string{}

	app.applyServiceEvent(svcEvent("session.text.delta", `{"sessionID":"ses_1","assistantMessageID":"msg_1","ordinal":0,"delta":"Hel"}`))
	app.applyServiceEvent(svcEvent("session.text.delta", `{"sessionID":"ses_1","assistantMessageID":"msg_1","ordinal":0,"delta":"lo"}`))
	app.applyServiceEvent(svcEvent("session.tool.called", `{"sessionID":"ses_1","assistantMessageID":"msg_1","id":"call_1","input":{"command":"seq 1 3"}}`))
	app.applyServiceEvent(svcEvent("session.tool.success", `{"sessionID":"ses_1","id":"call_1","content":[{"type":"text","text":"1\n2\n3\n"}],"metadata":{"exit":0}}`))
	app.applyServiceEvent(svcEvent("session.text.delta", `{"sessionID":"ses_1","assistantMessageID":"msg_1","ordinal":1,"delta":"Done"}`))

	kinds := []string{}
	for _, e := range app.model.Entries {
		kinds = append(kinds, e.Kind)
	}
	want := []string{EntryReply, EntryTool, EntryReply}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("kinds = %v, entries=%+v", kinds, app.model.Entries)
	}
	if app.model.Entries[0].Text != "Hello" || app.model.Entries[0].Streaming {
		t.Fatalf("first reply = %+v", app.model.Entries[0])
	}
	tool := app.model.Entries[1].Tool
	if tool.Name != "bash" || tool.Status != "completed" || tool.Output != "1\n2\n3\n" || tool.Target != "seq 1 3" {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestServiceContextFollowsAssistantSteps(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.toolInputs = map[string]string{}
	app.model.ContextSize = 1_000_000

	step := func(input, output, read int64) {
		app.applyServiceEvent(svcEvent("session.step.ended",
			`{"sessionID":"ses_1","assistantMessageID":"msg_1","tokens":{"input":`+strconv.FormatInt(input, 10)+`,"output":`+strconv.FormatInt(output, 10)+`,"reasoning":0,"cache":{"read":`+strconv.FormatInt(read, 10)+`,"write":0}}}`))
	}
	usage := func(input, read int64) {
		app.applyServiceEvent(svcEvent("session.usage.updated",
			`{"sessionID":"ses_1","cost":0,"tokens":{"input":`+strconv.FormatInt(input, 10)+`,"output":10,"reasoning":0,"cache":{"read":`+strconv.FormatInt(read, 10)+`,"write":0}}}`))
	}
	// Cumulative usage alone says nothing about the prompt size.
	usage(441, 0)
	app.mu.Lock()
	got := app.model.ContextUsed
	app.mu.Unlock()
	if got != 0 {
		t.Fatalf("after usage only ContextUsed = %d, want 0", got)
	}
	step(441, 10, 0)
	app.mu.Lock()
	got = app.model.ContextUsed
	app.mu.Unlock()
	if got != 451 {
		t.Fatalf("after step1 ContextUsed = %d, want 451", got)
	}
	step(491, 10, 14196)
	app.mu.Lock()
	got = app.model.ContextUsed
	app.mu.Unlock()
	if got != 14697 {
		t.Fatalf("after step2 ContextUsed = %d, want 14697", got)
	}
	// Compaction resets the context; its own large usage is not the
	// size of what the next request opens with.
	app.applyServiceEvent(svcEvent("session.compaction.started", `{"sessionID":"ses_1"}`))
	app.applyServiceEvent(svcEvent("session.compaction.ended", `{"sessionID":"ses_1","text":"summary"}`))
	usage(600, 500000)
	app.mu.Lock()
	got = app.model.ContextUsed
	app.mu.Unlock()
	if got != 0 {
		t.Fatalf("after compaction ContextUsed = %d, want 0", got)
	}
	step(700, 20, 300)
	app.mu.Lock()
	got = app.model.ContextUsed
	app.mu.Unlock()
	if got != 1020 {
		t.Fatalf("after post-compaction step ContextUsed = %d, want 1020", got)
	}
}

func TestServiceModelEventsRefreshContextSize(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.toolInputs = map[string]string{}
	app.catalogModels = []catalogModel{
		{ProviderID: "p", ID: "big", Enabled: true, Limit: &catalogLimit{Context: 4_194_304}},
		{ProviderID: "p", ID: "small", Enabled: true, Limit: &catalogLimit{Context: 200_000}},
	}
	app.model.Model = "p/big"
	app.model.ContextSize = 4_194_304
	app.model.ContextUsed = 3_000_000
	app.applyServiceEvent(svcEvent("session.model.selected", `{"sessionID":"ses_1","model":{"id":"small","providerID":"p"}}`))
	if app.model.Model != "p/small" || app.model.ContextSize != 200_000 || app.model.ContextUsed != 200_000 {
		t.Fatalf("model.selected: model %q used %d size %d", app.model.Model, app.model.ContextUsed, app.model.ContextSize)
	}
	app.model.ContextSize = 200_000
	app.model.ContextUsed = 100_000
	app.applyServiceEvent(svcEvent("session.step.started", `{"sessionID":"ses_1","model":{"id":"big","providerID":"p"}}`))
	if app.model.Model != "p/big" || app.model.ContextSize != 4_194_304 {
		t.Fatalf("step.started: model %q size %d", app.model.Model, app.model.ContextSize)
	}
}

func TestServicePermissionAndFormEvents(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.toolInputs = map[string]string{}

	app.applyServiceEvent(svcEvent("session.tool.called", `{"sessionID":"ses_1","id":"call_9","input":{"command":"rm -rf /tmp/x"}}`))
	app.applyServiceEvent(svcEvent("permission.asked", `{"id":"per_1","sessionID":"ses_1","action":"bash","resources":["rm -rf /tmp/x"],"source":{"type":"tool","messageID":"msg_1","id":"call_9"}}`))
	if len(app.approvals) != 1 || app.approvals[0].serverID != "per_1" {
		t.Fatalf("approvals = %+v", app.approvals)
	}
	tool := findToolIn(&app.model, "call_9")
	if tool == nil || !tool.Awaiting {
		t.Fatalf("tool awaiting = %+v", tool)
	}
	app.applyServiceEvent(svcEvent("permission.replied", `{"sessionID":"ses_1","id":"per_1","decision":"once"}`))
	if len(app.approvals) != 0 || tool.Awaiting || tool.Approved != "once" {
		t.Fatalf("after reply: approvals=%d tool=%+v", len(app.approvals), tool)
	}

	app.applyServiceEvent(svcEvent("form.created", `{"form":{"id":"frm_1","sessionID":"ses_1","title":"Questions","fields":[{"key":"q0","title":"Tea or coffee","description":"Tea or coffee?","type":"string","custom":true,"options":[{"value":"tea","label":"tea"},{"value":"coffee","label":"coffee"}]}]}}`))
	if len(app.questions) != 1 {
		t.Fatalf("questions = %d", len(app.questions))
	}
	q := app.questions[0]
	if q.formID != "frm_1" || len(q.items) != 1 || q.items[0].ID != "q0" || len(q.items[0].Choices) != 2 || !q.items[0].HasOther {
		t.Fatalf("question = %+v", q)
	}
	app.applyServiceEvent(svcEvent("form.cancelled", `{"form":{"id":"frm_1"}}`))
	if len(app.questions) != 0 {
		t.Fatalf("questions after cancel = %d", len(app.questions))
	}
}

func TestServiceEventIgnoresOtherSessions(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.applyServiceEvent(svcEvent("session.text.delta", `{"sessionID":"ses_other","assistantMessageID":"m","ordinal":0,"delta":"nope"}`))
	if len(app.model.Entries) != 0 {
		t.Fatalf("entries = %+v", app.model.Entries)
	}
}

func lastEntry(m *Model, kind string) *Entry {
	for i := len(m.Entries) - 1; i >= 0; i-- {
		if m.Entries[i].Kind == kind {
			return &m.Entries[i]
		}
	}
	return nil
}

func TestServiceFailedToolSettlesWithStructuredError(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.applyServiceEvent(svcEvent("session.tool.called", `{"sessionID":"ses_1","id":"call_1","input":{"command":"false"}}`))
	app.applyServiceEvent(svcEvent("session.tool.failed", `{"sessionID":"ses_1","id":"call_1","error":{"type":"api","message":"exit status 1"},"executed":true}`))
	tool := findToolIn(&app.model, "call_1")
	if tool == nil || tool.Status != "failed" || !strings.Contains(tool.Output, "exit status 1") {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestServiceToolNameFromInputStarted(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.applyServiceEvent(svcEvent("session.tool.input.started", `{"sessionID":"ses_1","assistantMessageID":"m","id":"call_1","name":"edit"}`))
	app.applyServiceEvent(svcEvent("session.tool.called", `{"sessionID":"ses_1","id":"call_1","input":{"filePath":"a.go","oldString":"a","newString":"b"}}`))
	tool := findToolIn(&app.model, "call_1")
	if tool == nil || tool.Name != "edit" {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestServiceCompactionSummary(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.applyServiceEvent(svcEvent("session.compaction.started", `{"sessionID":"ses_1"}`))
	app.applyServiceEvent(svcEvent("session.compaction.delta", `{"sessionID":"ses_1","text":"half "}`))
	app.applyServiceEvent(svcEvent("session.compaction.delta", `{"sessionID":"ses_1","text":"done"}`))
	app.applyServiceEvent(svcEvent("session.compaction.ended", `{"sessionID":"ses_1","reason":"manual","text":"half done"}`))
	e := lastEntry(&app.model, EntryNotice)
	if e == nil || !strings.Contains(e.Text, "half done") {
		t.Fatalf("notice = %+v", e)
	}
}

func TestServiceRetryUsesStructuredError(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.applyServiceEvent(svcEvent("session.retry.scheduled", `{"sessionID":"ses_1","assistantMessageID":"m","attempt":2,"at":1,"error":{"type":"api","message":"rate limited"}}`))
	e := lastEntry(&app.model, EntryNotice)
	if e == nil || !strings.Contains(e.Text, "rate limited") || !strings.Contains(e.Text, "attempt 2") {
		t.Fatalf("notice = %+v", e)
	}
}

func TestServiceChildPermissionSurfacesInParent(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.applyServiceEvent(svcEvent("permission.asked", `{"id":"per_1","sessionID":"ses_child","action":"bash","resources":["rm -rf /tmp/x"],"source":{"id":"call_9"}}`))
	if len(app.approvals) != 1 || app.approvals[0].sessionID != "ses_child" {
		t.Fatalf("approvals = %+v", app.approvals)
	}
	if tool := findToolIn(&app.model, "call_9"); tool == nil || !tool.Awaiting {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestServiceDeletedSessionStopsTurn(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.mu.Lock()
	app.prompting = true
	app.model.Working = true
	app.queue = []queuedPrompt{{text: "later"}}
	app.mu.Unlock()
	app.applyServiceEvent(svcEvent("session.deleted", `{"sessionID":"ses_1"}`))
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.prompting || app.model.Working || len(app.queue) != 0 {
		t.Fatalf("prompting=%v working=%v queue=%d", app.prompting, app.model.Working, len(app.queue))
	}
	if e := lastEntry(&app.model, EntryNotice); e == nil {
		t.Fatal("no notice for the deleted session")
	}
}

func TestServiceInterruptedTurnIsNotAPromptError(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.mu.Lock()
	app.prompting = true
	app.model.Working = true
	app.model.AppendChunk(EntryReply, "m1", "partial")
	app.mu.Unlock()
	app.applyServiceEvent(svcEvent("session.execution.interrupted", `{"sessionID":"ses_1","reason":"user"}`))
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.prompting || app.model.Working {
		t.Fatalf("prompting=%v working=%v", app.prompting, app.model.Working)
	}
	if e := lastEntry(&app.model, EntryReply); e == nil || !e.Interrupted || e.Streaming {
		t.Fatalf("reply = %+v, want settled interrupted", e)
	}
	if e := lastEntry(&app.model, EntryNotice); e != nil && strings.Contains(e.Text, "prompt error") {
		t.Fatalf("interrupt shown as an error: %+v", e)
	}
}

func TestServiceFailedTurnShowsPromptError(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.svcMode = true
	app.mu.Lock()
	app.prompting = true
	app.model.Working = true
	app.mu.Unlock()
	app.applyServiceEvent(svcEvent("session.execution.failed", `{"sessionID":"ses_1","error":{"type":"api","message":"boom"}}`))
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.prompting || app.model.Working {
		t.Fatalf("prompting=%v working=%v", app.prompting, app.model.Working)
	}
	if e := lastEntry(&app.model, EntryNotice); e == nil || !strings.Contains(e.Text, "prompt error: boom") {
		t.Fatalf("notice = %+v", e)
	}
}

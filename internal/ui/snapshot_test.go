package ui

import (
	"encoding/json"
	"strings"
	"testing"

	server "github.com/linuxmobile/tern-opencode/internal/server"
)

func snapshotFixture(t *testing.T) []server.Message {
	t.Helper()
	raw := `[
	 {"id":"msg_u1","time":{"created":500},"type":"user","text":"Run seq 1 3. Then say done."},
	 {"id":"msg_a1","time":{"created":1000,"completed":1500},"type":"assistant","content":[
	   {"type":"reasoning","text":""},
	   {"type":"text","text":"Running that command now."}
	 ]},
	 {"id":"msg_a2","time":{"created":2000,"completed":2600},"type":"assistant","agent":"build","model":{"id":"m1","providerID":"p1"},"content":[
	   {"type":"reasoning","text":"thinking silently"},
	   {"type":"tool","id":"call_1","name":"shell","state":{"status":"completed","input":{"command":"seq 1 3"},"content":[{"type":"text","text":"1\n2\n3\n"}],"metadata":{"exit":0}},"time":{"created":2100,"completed":2400}},
	   {"type":"text","text":"Done."}
	 ]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	return msgs
}

func TestBuildSnapshot(t *testing.T) {
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, snapshotFixture(t))
	kinds := []string{}
	for _, e := range m.Entries {
		kinds = append(kinds, e.Kind)
	}
	want := []string{EntryUser, EntryReply, EntryThought, EntryTool, EntryReply}
	if len(kinds) != len(want) {
		t.Fatalf("entry kinds = %v, want %v (all: %+v)", kinds, want, m.Entries)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("entry[%d] = %s, want %s", i, kinds[i], want[i])
		}
	}
	tool := m.Entries[3].Tool
	if tool.Name != "shell" || tool.Kind != "execute" || tool.Status != "completed" {
		t.Fatalf("tool = %+v", tool)
	}
	if tool.Target != "seq 1 3" || tool.TargetKind != "command" {
		t.Fatalf("tool target = %+v", tool)
	}
	if tool.Output != "1\n2\n3\n" || tool.TookMs != 300 {
		t.Fatalf("tool output/took = %q/%d", tool.Output, tool.TookMs)
	}
	reply := m.Entries[4]
	if reply.FinishedMs != 2600 || reply.Streaming {
		t.Fatalf("final reply = %+v", reply)
	}
}

func TestBuildSnapshotSubagentChildRunning(t *testing.T) {
	raw := `[
	 {"id":"msg_u1","time":{"created":100},"type":"user","text":"Audit both halves."},
	 {"id":"msg_a1","time":{"created":200,"completed":300},"type":"assistant","agent":"build","model":{"id":"m1","providerID":"p1"},"content":[
	   {"type":"tool","id":"call_s","name":"subagent","state":{"status":"completed","input":{"agent":"explore","description":"Audit app/render","prompt":"audit"},"metadata":{"sessionID":"ses_kid","status":"running"}},"time":{"created":210,"completed":250}}
	 ]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	var tool *Tool
	for _, e := range m.Entries {
		if e.Tool != nil {
			tool = e.Tool
		}
	}
	if tool == nil || tool.ChildID != "ses_kid" || !tool.ChildRunning {
		t.Fatalf("tool = %+v, want child ses_kid still running", tool)
	}
}

func TestBuildSnapshotAbortedAssistant(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want []string // entry kinds
	}{
		{"aborted with text", `{"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","finish":"error","error":{"type":"aborted","message":"Step interrupted"},"content":[{"type":"text","text":"partial"}]}`, []string{EntryUser, EntryReply}},
		{"aborted empty content", `{"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","finish":"error","error":{"type":"aborted","message":"Step interrupted"},"content":[]}`, []string{EntryUser, EntryReply}},
		{"aborted reasoning only", `{"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","finish":"error","error":{"type":"aborted","message":"Step interrupted"},"content":[{"type":"reasoning","text":"thinking"}]}`, []string{EntryUser, EntryThought, EntryReply}},
		{"aborted v1 shape", `{"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","error":{"name":"MessageAbortedError","data":{"message":"Aborted"}},"content":[{"type":"text","text":"partial"}]}`, []string{EntryUser, EntryReply}},
		{"provider error not aborted", `{"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","finish":"error","error":{"type":"provider.rate-limit","message":"slow down"},"content":[{"type":"text","text":"partial"}]}`, []string{EntryUser, EntryReply}},
	}
	for _, tc := range cases {
		raw := `[{"id":"msg_u1","time":{"created":50},"type":"user","text":"hi"},` + tc.msg + `]`
		var msgs []server.Message
		if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
			t.Fatal(err)
		}
		m := &Model{Dir: "/ws"}
		buildSnapshot(m, msgs)
		kinds := []string{}
		for _, e := range m.Entries {
			kinds = append(kinds, e.Kind)
		}
		if strings.Join(kinds, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("%s: kinds = %v, want %v (entries %+v)", tc.name, kinds, tc.want, m.Entries)
		}
		last := m.Entries[len(m.Entries)-1]
		wantInterrupted := tc.name != "provider error not aborted"
		if last.Kind != EntryReply || last.Interrupted != wantInterrupted {
			t.Fatalf("%s: last = %+v, want reply interrupted=%v", tc.name, last, wantInterrupted)
		}
	}
}

func TestBuildSnapshotUserFiles(t *testing.T) {
	raw := `[
	 {"id":"msg_u1","time":{"created":100},"type":"user","text":"@pasted-image-1.png hi","files":[
	   {"data":"aGVsbG8=","mime":"image/png","source":{"type":"inline"},"name":"pasted-image-1.png","mention":{"start":0,"end":19,"text":"@pasted-image-1.png"}}
	 ]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	if len(m.Entries) != 1 || m.Entries[0].Kind != EntryUser {
		t.Fatalf("entries = %+v", m.Entries)
	}
	atts := m.Entries[0].Attachments
	if len(atts) != 1 || atts[0].Name != "pasted-image-1.png" || atts[0].Mime != "image/png" || atts[0].Data != "aGVsbG8=" {
		t.Fatalf("atts = %+v", atts)
	}
}

func TestBuildSnapshotToolFileContent(t *testing.T) {
	raw := `[
	 {"id":"msg_a1","time":{"created":100,"completed":200},"type":"assistant","content":[
	   {"type":"tool","id":"call_r","name":"read","state":{"status":"completed","input":{"filePath":"/tmp/shot.png"},"content":[{"type":"text","text":"Image read successfully"},{"type":"file","uri":"data:image/png;base64,aGVsbG8=","mime":"image/png"}],"metadata":{}},"time":{"created":100,"completed":150}}
	 ]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	if len(m.Entries) != 1 || m.Entries[0].Tool == nil {
		t.Fatalf("entries = %+v", m.Entries)
	}
	tool := m.Entries[0].Tool
	if tool.Output != "Image read successfully" || len(tool.Media) != 1 {
		t.Fatalf("tool output/media = %q/%+v", tool.Output, tool.Media)
	}
	att := tool.Media[0]
	if att.Name != "shot.png" || att.Mime != "image/png" || att.Data != "aGVsbG8=" {
		t.Fatalf("media = %+v", att)
	}
}

func TestBuildSnapshotContextUsedFromLastAssistant(t *testing.T) {
	raw := `[
	 {"id":"msg_a1","time":{"created":100},"type":"assistant","tokens":{"input":9000,"output":50,"cache":{"read":8000,"write":10}},"content":[{"type":"text","text":"old"}]},
	 {"id":"msg_a2","time":{"created":200},"type":"assistant","tokens":{"input":321,"output":59,"cache":{"read":144244,"write":0}},"content":[{"type":"text","text":"new"}]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	if m.ContextUsed != 144624 {
		t.Fatalf("context used = %d, want the last message's full token count", m.ContextUsed)
	}
}

func TestBuildSnapshotCompactionResetsContextAndKeepsNotice(t *testing.T) {
	raw := `[
	 {"id":"msg_a1","time":{"created":100},"type":"assistant","tokens":{"input":500000,"output":100,"cache":{"read":60000,"write":0}},"content":[{"type":"text","text":"before"}]},
	 {"id":"msg_c1","time":{"created":150},"type":"compaction","status":"completed","reason":"manual","summary":"The goal was X.","tokens":{"input":560000,"output":300}},
	 {"id":"msg_a2","time":{"created":200},"type":"assistant","tokens":{"input":3000,"output":40,"cache":{"read":1000,"write":0}},"content":[{"type":"text","text":"after"}]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	if m.ContextUsed != 4040 {
		t.Fatalf("context used = %d, want only the reply after the compaction", m.ContextUsed)
	}
	if n := lastEntry(m, EntryNotice); n == nil || !strings.Contains(n.Text, "Context compacted") {
		t.Fatalf("compaction notice = %+v", n)
	}
}

func TestBuildSnapshotCompactionLastHidesContext(t *testing.T) {
	raw := `[
	 {"id":"msg_a1","time":{"created":100},"type":"assistant","tokens":{"input":500000,"output":100,"cache":{"read":60000,"write":0}},"content":[{"type":"text","text":"before"}]},
	 {"id":"msg_c1","time":{"created":150},"type":"compaction","status":"completed","reason":"manual","summary":"The goal was X.","tokens":{"input":560000,"output":300}}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	if m.ContextUsed != 0 {
		t.Fatalf("context used = %d, want none after the last compaction", m.ContextUsed)
	}
	if n := lastEntry(m, EntryNotice); n == nil || !strings.Contains(n.Text, "Context compacted") {
		t.Fatalf("compaction notice = %+v", n)
	}
}

func TestBuildSnapshotTodowrite(t *testing.T) {
	raw := `[
	 {"id":"msg_t","time":{"created":100},"type":"assistant","content":[
	   {"type":"tool","id":"call_t","name":"todowrite","state":{"status":"completed","input":{"todos":[{"content":"One","status":"completed"},{"content":"Two","status":"in_progress"}]},"content":[{"type":"text","text":"ok"}]},"time":{"created":100,"completed":200}}
	 ]}
	]`
	var msgs []server.Message
	if err := json.Unmarshal([]byte(raw), &msgs); err != nil {
		t.Fatal(err)
	}
	m := &Model{Dir: "/ws"}
	buildSnapshot(m, msgs)
	plans := 0
	for _, e := range m.Entries {
		if e.Kind == EntryPlan {
			plans++
			if len(e.Plan) != 2 || e.Plan[1].Status != "in_progress" {
				t.Fatalf("plan = %+v", e.Plan)
			}
		}
	}
	if plans != 1 {
		t.Fatalf("plan entries = %d, entries=%+v", plans, m.Entries)
	}
}

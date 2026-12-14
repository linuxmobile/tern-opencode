package ui

import (
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func testApp() *App {
	return &App{renderCh: make(chan struct{}, 1)}
}

func TestChooseOption(t *testing.T) {
	options := []ApprovalOption{
		{ID: "o1", Kind: "allow_once"},
		{ID: "o2", Kind: "allow_always"},
		{ID: "o3", Kind: "reject_once"},
	}
	cases := []struct{ act, scope, want string }{
		{"allow", "once", "o1"},
		{"always", "always", "o2"},
		{"always", "session", "o2"},
		{"deny", "", "o3"},
	}
	for _, tc := range cases {
		if got := chooseOption(options, tc.act, tc.scope); got != tc.want {
			t.Errorf("chooseOption(%s,%s) = %s, want %s", tc.act, tc.scope, got, tc.want)
		}
	}
	if got := chooseOption(nil, "allow", ""); got != "" {
		t.Errorf("empty options = %q, want empty", got)
	}
}

func TestResolveApproval(t *testing.T) {
	app := testApp()
	tool := &Tool{ID: "call_1"}
	app.model.Entries = append(app.model.Entries, Entry{Kind: EntryTool, ID: "call_1", Tool: tool})
	ap := &pendingApproval{
		toolCallID: "call_1",
		options:    []ApprovalOption{{ID: "o1", Kind: "allow_once"}, {ID: "o2", Kind: "allow_always"}},
		answer:     make(chan approvalAnswer, 1),
	}
	app.approvals = append(app.approvals, ap)
	tool.Awaiting = true

	app.resolveApproval("call_1", "always", "always")

	if len(app.approvals) != 0 {
		t.Fatalf("approval not removed: %d left", len(app.approvals))
	}
	if tool.Awaiting {
		t.Fatal("tool still awaiting")
	}
	if tool.Approved != "always" {
		t.Fatalf("approved = %q, want always", tool.Approved)
	}
	select {
	case ans := <-ap.answer:
		if ans.optionID != "o2" {
			t.Fatalf("option = %q, want o2", ans.optionID)
		}
	default:
		t.Fatal("no answer delivered")
	}
}

func TestQuestionFlow(t *testing.T) {
	app := testApp()
	pq := &pendingQuestion{
		items: []QuestionPrompt{
			{ID: "color", Prompt: "Color", Choices: []Choice{{Value: "red"}, {Value: "blue"}}, HasOther: true},
			{ID: "size", Prompt: "Size", Choices: []Choice{{Value: "s"}, {Value: "l"}}},
		},
		answers: map[string]any{},
		other:   map[string]string{},
		answer:  make(chan questionAnswer, 1),
	}
	app.questions = append(app.questions, pq)

	app.questionPick(1)
	app.questionSetAnswer("size", "l")
	app.questionAction("next", "", nil)
	if pq.step != 1 {
		t.Fatalf("step = %d, want 1", pq.step)
	}
	pq.other["color"] = "teal"
	app.questionSubmit()

	select {
	case ans := <-pq.answer:
		if ans.declined {
			t.Fatal("declined")
		}
		if ans.content["color"] != "blue" || ans.content["size"] != "l" || ans.content["color_custom"] != "teal" {
			t.Fatalf("content = %v", ans.content)
		}
	default:
		t.Fatal("no answer delivered")
	}
}

func TestQuestionActionSubmitDelivers(t *testing.T) {
	app := testApp()
	pq := &pendingQuestion{
		items: []QuestionPrompt{
			{ID: "color", Prompt: "Color", Choices: []Choice{{Value: "red"}, {Value: "blue"}}},
		},
		answers: map[string]any{},
		other:   map[string]string{},
		answer:  make(chan questionAnswer, 1),
	}
	app.questions = append(app.questions, pq)

	// The mouse Send button routes here (act=submit with values);
	// it must deliver, not just merge.
	app.questionAction("submit", "", map[string]any{"color": "blue"})

	select {
	case ans := <-pq.answer:
		if ans.declined || ans.content["color"] != "blue" {
			t.Fatalf("content = %+v", ans)
		}
	default:
		t.Fatal("submit action delivered no answer")
	}
}

func TestQuestionDecline(t *testing.T) {
	app := testApp()
	pq := &pendingQuestion{answers: map[string]any{}, other: map[string]string{}, answer: make(chan questionAnswer, 1)}
	app.questions = append(app.questions, pq)
	app.questionDecline()
	select {
	case ans := <-pq.answer:
		if !ans.declined {
			t.Fatal("not declined")
		}
	default:
		t.Fatal("no answer delivered")
	}
}

func TestCancelApprovals(t *testing.T) {
	app := testApp()
	ap := &pendingApproval{toolCallID: "call_1", answer: make(chan approvalAnswer, 1)}
	app.approvals = append(app.approvals, ap)
	app.cancelApprovals()
	if len(app.approvals) != 0 {
		t.Fatal("approvals not cleared")
	}
	select {
	case ans := <-ap.answer:
		if !ans.cancelled {
			t.Fatal("answer not cancelled")
		}
	default:
		t.Fatal("no cancel delivered")
	}
}

func TestApprovalReplyInvalidatesTranscript(t *testing.T) {
	app := testApp()
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "t1", Tool: &Tool{ID: "t1", Name: "bash", Awaiting: true}}}
	app.approvals = []*pendingApproval{{
		toolCallID: "t1",
		options:    []ApprovalOption{{ID: "o1", Kind: "allow_once"}},
		answer:     make(chan approvalAnswer, 1),
	}}
	if nodes := frozenTranscript(&app.model, handlers{}); len(nodes) != 1 {
		t.Fatalf("warm nodes = %d", len(nodes))
	}
	app.resolveApproval("t1", "allow", "")
	nodes := frozenTranscript(&app.model, handlers{})
	node, ok := nodes[0].(tern.Node)
	if !ok || node.Props["approved"] != string(ui.ApprovedOnce) || node.Props["status"] == string(ui.Asking) {
		t.Fatalf("tool node = %+v", nodes[0])
	}
}

func TestBusyNewKeepsDraft(t *testing.T) {
	app := testApp()
	app.model.SetDraft("/new")
	app.mu.Lock()
	app.prompting = true
	app.mu.Unlock()
	if err := app.submit(); err != nil {
		t.Fatal(err)
	}
	if app.model.Draft != "/new" {
		t.Fatalf("draft = %q, want it untouched", app.model.Draft)
	}
	if len(app.undoStack) != 0 {
		t.Fatalf("undo stack = %d", len(app.undoStack))
	}
}

func TestFindToolLooksInViewedChild(t *testing.T) {
	app := testApp()
	app.model.Entries = []Entry{{Kind: EntryTool, Tool: &Tool{ID: "parent"}}}
	app.childModel.Entries = []Entry{{Kind: EntryTool, Tool: &Tool{ID: "child"}}}
	app.viewingChild = "ses_c"
	if tool := app.findToolLocked("child"); tool == nil || tool.ID != "child" {
		t.Fatalf("child tool = %+v", tool)
	}
	if tool := app.findToolLocked("parent"); tool == nil || tool.ID != "parent" {
		t.Fatalf("parent tool = %+v", tool)
	}
}

func TestSubmitAdvancesTurnGen(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.mu.Lock()
	app.sendable = true
	app.mu.Unlock()
	app.model.SetDraft("hello")
	before := app.turnGen()
	if err := app.submit(); err != nil {
		t.Fatal(err)
	}
	if got := app.turnGen(); got != before+1 {
		t.Fatalf("turn gen = %d, want %d", got, before+1)
	}
}

package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	opserver "github.com/linuxmobile/tern-opencode/internal/server"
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

func formReplyApp(t *testing.T) (*App, *pendingQuestion, chan map[string]any) {
	t.Helper()
	bodies := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies <- body
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	app := testApp()
	app.svc = &opserver.Client{Base: srv.URL, HTTP: srv.Client()}
	pq := &pendingQuestion{
		formID:    "frm_1",
		sessionID: "ses_1",
		items: []QuestionPrompt{
			{ID: "q0", Prompt: "Build as mocked?", Choices: []Choice{{Value: "as mocked", Label: "as mocked"}}, HasOther: true},
		},
		answers: map[string]any{},
		other:   map[string]string{},
		answer:  make(chan questionAnswer, 1),
	}
	app.questions = append(app.questions, pq)
	return app, pq, bodies
}

func TestQuestionOtherEditQualifiedID(t *testing.T) {
	app := testApp()
	pq := &pendingQuestion{
		items:   []QuestionPrompt{{ID: "q0", Prompt: "Build as mocked?", HasOther: true}},
		answers: map[string]any{},
		other:   map[string]string{},
		answer:  make(chan questionAnswer, 1),
	}
	app.questions = append(app.questions, pq)

	if err := app.handle(&tern.Edit{ID: "dock.questions.q0.other", From: 0, To: 0, Text: "tweak first", Cursor: 11, Len: 0}); err != nil {
		t.Fatal(err)
	}
	if pq.other["q0"] != "tweak first" {
		t.Fatalf("other = %v, want tweak first under q0", pq.other)
	}
	app.questionSubmit()
	select {
	case ans := <-pq.answer:
		if ans.content["q0_custom"] != "tweak first" {
			t.Fatalf("content = %v, want q0_custom tweak first", ans.content)
		}
	default:
		t.Fatal("no answer delivered")
	}
}

func TestQuestionSubmitValueAnswers(t *testing.T) {
	app, pq, bodies := formReplyApp(t)
	node := questionsNode(pq.view(), handlers{act: app.questionAction, change: app.questionSetAnswer, selectQ: app.questionSelect}).(ui.Questions)
	node.OnAction["submit"](&tern.Action{Act: "submit", Value: map[string]any{"q0": "as mocked"}})
	select {
	case body := <-bodies:
		answer, _ := body["answer"].(map[string]any)
		if answer["q0"] != "as mocked" {
			t.Fatalf("answer = %v, want q0 as mocked", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no form reply")
	}
}

func TestQuestionOtherAnswerReachesForm(t *testing.T) {
	app, pq, bodies := formReplyApp(t)
	if err := app.handle(&tern.Edit{ID: "dock.questions.q0.other", From: 0, To: 0, Text: "use the alternative hero", Cursor: 24, Len: 0}); err != nil {
		t.Fatal(err)
	}
	node := questionsNode(pq.view(), handlers{act: app.questionAction, change: app.questionSetAnswer, selectQ: app.questionSelect}).(ui.Questions)
	if node.Answers["q0"] != "use the alternative hero" {
		t.Fatalf("rendered answers = %v, want other text under q0", node.Answers)
	}
	node.OnAction["submit"](&tern.Action{Act: "submit", Value: map[string]any{"q0": "use the alternative hero"}})
	select {
	case body := <-bodies:
		answer, _ := body["answer"].(map[string]any)
		if answer["q0"] != "use the alternative hero" {
			t.Fatalf("answer = %v, want q0 use the alternative hero", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no form reply")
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

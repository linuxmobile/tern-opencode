package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func welcomeLockup(t *testing.T, h handlers) (ui.Row, ui.Col) {
	t.Helper()
	m := &Model{Dir: "/tmp/ws", Model: "opencode-go/free", Mode: "build", ContextUsed: 5, ContextSize: 100}
	el := welcomeNode(m, h)
	card, ok := el.(ui.Card)
	if !ok {
		t.Fatalf("welcome node type %T", el)
	}
	if card.Role != "omp.welcome" {
		t.Fatalf("welcome role = %q", card.Role)
	}
	lockup, ok := card.Children[0].(ui.Row)
	if !ok || lockup.Role != "omp.welcome.lockup" {
		t.Fatalf("lockup = %T role %q", card.Children[0], lockup.Role)
	}
	mark, ok := lockup.Children[1].(ui.Col)
	if !ok || mark.Role != "omp.welcome.mark" {
		t.Fatalf("mark = %T role %q", lockup.Children[1], mark.Role)
	}
	return lockup, mark
}

func TestWelcomeNodeLogoImage(t *testing.T) {
	h := handlers{suggest: func(string) {}, cycleMode: func() {}, version: "0.1.0", logoBlob: "blob-1"}
	lockup, mark := welcomeLockup(t, h)
	img, ok := lockup.Children[0].(ui.Image)
	if !ok {
		t.Fatalf("logo type %T", lockup.Children[0])
	}
	if img.Role != "topencode.logo" || img.Blob != "blob-1" || img.W != 52 || img.H != 52 {
		t.Fatalf("logo = %+v", img)
	}
	wordmark, ok := mark.Children[0].(ui.Text)
	if !ok || wordmark.Role != "omp.welcome.wordmark" || len(wordmark.Spans) == 0 || wordmark.Spans[0].T != "OpenCode" {
		t.Fatalf("wordmark = %+v", mark.Children[0])
	}
	version, ok := mark.Children[1].(ui.Text)
	if !ok || version.Role != "omp.welcome.version" || len(version.Spans) == 0 || !strings.HasPrefix(version.Spans[0].T, "v0.1.0") {
		t.Fatalf("version = %+v", mark.Children[1])
	}
}

func TestWelcomeNodeLogoFallback(t *testing.T) {
	h := handlers{suggest: func(string) {}, cycleMode: func() {}, version: "0.1.0"}
	lockup, _ := welcomeLockup(t, h)
	icon, ok := lockup.Children[0].(ui.Icon)
	if !ok || icon.Name != ui.IconSparkle {
		t.Fatalf("fallback logo = %T %+v", lockup.Children[0], lockup.Children[0])
	}
}

func TestWelcomeHasNoMetaRow(t *testing.T) {
	h := handlers{suggest: func(string) {}, cycleMode: func() {}, version: "0.1.0"}
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "anthropic/claude-opus-5", Effort: "xhigh"}
	card := welcomeNode(m, h).(ui.Card)
	if len(card.Children) != 2 {
		t.Fatalf("welcome children = %d, want lockup + suggestions only", len(card.Children))
	}
	if _, ok := card.Children[1].(ui.Suggestions); !ok {
		t.Fatalf("welcome[1] = %T, want Suggestions", card.Children[1])
	}
}

func TestTranscriptWelcomeIsDirectCard(t *testing.T) {
	nodes := transcript(&Model{Dir: "/tmp/ws"}, handlers{suggest: func(string) {}, cycleMode: func() {}})
	if len(nodes) != 1 {
		t.Fatalf("transcript nodes = %d", len(nodes))
	}
	card, ok := nodes[0].(ui.Card)
	if !ok || card.Role != "omp.welcome" {
		t.Fatalf("transcript[0] = %T role %q", nodes[0], card.Role)
	}
	var sawSuggestions bool
	for _, child := range card.Children {
		if _, ok := child.(ui.Suggestions); ok {
			sawSuggestions = true
		}
	}
	if !sawSuggestions {
		t.Fatal("welcome card missing suggestions")
	}
}

func TestModeMenuLabelFallback(t *testing.T) {
	opts := []configChoice{{Value: "build", Label: "Build"}, {Value: "plan", Label: "Plan"}}
	menu, ok := modeMenu(&Model{ModeOpts: opts}, handlers{}).(ui.Menu)
	if !ok || menu.Text != "Build" {
		t.Fatalf("empty mode menu text = %q, want first option Build", menu.Text)
	}
	menu, ok = modeMenu(&Model{Mode: "plan", ModeOpts: opts}, handlers{}).(ui.Menu)
	if !ok || menu.Text != "Plan" {
		t.Fatalf("plan mode menu text = %q, want Plan", menu.Text)
	}
}

func TestUserAttachmentsWrapInRow(t *testing.T) {
	e := Entry{Kind: EntryUser, Text: "look", Attachments: []entryAttachment{
		{Name: "pasted-image-1.png", Mime: "image/png", Blob: "b1"},
		{Name: "pasted-image-2.png", Mime: "image/png", Blob: "b2"},
		{Name: "pasted-image-3.png", Mime: "image/png", Blob: "b3"},
	}}
	msg, ok := entryNode(0, e, handlers{}, "/tmp/ws").(ui.Message)
	if !ok {
		t.Fatal("user entry is not a message")
	}
	row, ok := msg.Children[0].(ui.Row)
	if !ok {
		t.Fatalf("first child = %T, want wrapping row", msg.Children[0])
	}
	if !row.Wrap || row.Gap != ui.GapSM || len(row.Children) != 3 {
		t.Fatalf("row wrap = %v gap = %q children = %d, want wrapping sm row of 3", row.Wrap, row.Gap, len(row.Children))
	}
	for j, child := range row.Children {
		att, ok := child.(ui.Attachment)
		if !ok || att.Key != fmt.Sprintf("u0-a%d", j) || att.Variant != ui.AttachmentTile {
			t.Fatalf("tile %d = %+v", j, child)
		}
	}
	if _, ok := msg.Children[1].(ui.Text); !ok {
		t.Fatalf("second child = %T, want the prompt text", msg.Children[1])
	}
}

func TestOpenCodeIconPNG(t *testing.T) {
	if len(openCodeIconPNG) < 100000 {
		t.Fatalf("icon bytes = %d", len(openCodeIconPNG))
	}
	if string(openCodeIconPNG[:4]) != "\x89PNG" {
		t.Fatalf("icon magic = %q", openCodeIconPNG[:4])
	}
}

func TestStylesCSS(t *testing.T) {
	raw, err := os.ReadFile("../../styles.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	for _, want := range []string{
		"data-surface='topencode.chat'",
		"topencode.logo",
		"omp-intro(",
		"topencode-intro-clock",
		"-stencil-time: 3600s",
		".sf-questions",
		"margin-left: auto",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("styles.css missing %s", want)
		}
	}
}

func TestQuestionsNodeCapsWidth(t *testing.T) {
	node, ok := questionsNode(&questionView{items: []QuestionPrompt{{ID: "q0", Prompt: "Pick"}}}, handlers{}).(ui.Questions)
	if !ok {
		t.Fatal("questions node is not ui.Questions")
	}
	if node.Max == nil || node.Max.W.IsZero() {
		t.Fatalf("questions max = %+v, want a width bound", node.Max)
	}
}

func TestEntryMessageNodes(t *testing.T) {
	h := handlers{}
	user := entryNode(0, Entry{Kind: EntryUser, Text: "hi"}, h, "")
	msg, ok := user.(ui.Message)
	if !ok || msg.Side != ui.MessageEnd || msg.Author != "You" {
		t.Fatalf("user node = %T %+v", user, msg)
	}
	reply := entryNode(1, Entry{Kind: EntryReply, Text: "hello", Streaming: true}, h, "")
	rmsg, ok := reply.(ui.Message)
	if !ok || rmsg.Author != "OpenCode" || !rmsg.Pending {
		t.Fatalf("reply node = %T %+v", reply, rmsg)
	}
	if len(rmsg.Children) != 1 {
		t.Fatalf("reply children = %d", len(rmsg.Children))
	}
	md, ok := rmsg.Children[0].(ui.Md)
	if !ok || !md.Stream {
		t.Fatalf("reply body = %T %+v", rmsg.Children[0], md)
	}
}

func TestChildFoldsOnlyTheFirstPrompt(t *testing.T) {
	m := &Model{Entries: []Entry{
		{Kind: EntryUser, Text: "Role: support\nlong task body"},
		{Kind: EntryReply, Text: "working"},
		{Kind: EntryUser, Text: "follow-up"},
	}}
	nodes := transcript(m, handlers{foldPrompt: true})
	if len(nodes) != 3 {
		t.Fatalf("nodes = %d", len(nodes))
	}
	task, ok := nodes[0].(ui.Section)
	if !ok || !task.Collapsible || !task.Collapsed {
		t.Fatalf("task prompt = %T %+v", nodes[0], task)
	}
	if got := task.Head.String(); got != "Task prompt \u00b7 Role: support" {
		t.Fatalf("task head = %q", got)
	}
	if len(task.Children) != 1 {
		t.Fatalf("task children = %d", len(task.Children))
	}
	if _, ok := nodes[2].(ui.Message); !ok {
		t.Fatalf("follow-up = %T, want a message", nodes[2])
	}
}

func TestBarNodeHasNoCwdText(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "p/m"}
	h := handlers{plusPick: func(string) {}, setModel: func(string) {}, setMode: func(string) {}}
	row, ok := barNode(m, h, true).(ui.Row)
	if !ok {
		t.Fatal("bar node is not a row")
	}
	for _, child := range row.Children {
		if txt, ok := child.(ui.Text); ok && txt.Role == "omp.composer.cwd" {
			t.Fatalf("bar still renders cwd text %q", txt.Text)
		}
	}
}

func TestBarShortModelLabels(t *testing.T) {
	choices := optionChoices(acp.ConfigOption{ID: "model", Options: []acp.OptionItem{
		{Value: "opencode-go/muse-ember-1.1-free", Name: "opencode-go/muse-ember-1.1-free"},
		{Value: "anthropic/claude-sonnet-4-5", Name: "Anthropic / Claude Sonnet 4.5"},
	}})
	if choices[0].Label != "muse-ember-1.1-free" || choices[0].Detail != "opencode-go" {
		t.Fatalf("full-id choice = %+v", choices[0])
	}
	if choices[1].Label != "Claude Sonnet 4.5" || choices[1].Detail != "Anthropic" {
		t.Fatalf("named choice = %+v", choices[1])
	}

	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "x/y-z-long-model", ModelOpts: choices}
	h := handlers{setModel: func(string) {}, setMode: func(string) {}}
	row := barNode(m, h, true).(ui.Row)
	found := false
	for _, child := range row.Children {
		rw, ok := child.(ui.Row)
		if !ok || rw.Key != "omp.composer.model" {
			continue
		}
		found = true
		var label string
		for _, sub := range rw.Children {
			if tx, ok := sub.(ui.Text); ok {
				label = tx.Text
			}
		}
		if label != "y-z-long-model" {
			t.Fatalf("label = %q, want shortened id", label)
		}
	}
	if !found {
		t.Fatal("model chip missing")
	}
}

func TestEffortLevelMapping(t *testing.T) {
	cases := map[string]ui.EffortLevel{
		"default": ui.EffortAuto,
		"auto":    ui.EffortAuto,
		"off":     ui.EffortOff,
		"low":     ui.EffortLow,
		"medium":  ui.EffortMedium,
		"high":    ui.EffortHigh,
		"max":     ui.EffortMax,
		"":        "",
	}
	for id, want := range cases {
		if got := effortLevel(id); got != want {
			t.Errorf("effortLevel(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestComposerEffortDefaultIsAuto(t *testing.T) {
	ef, ok := effortNode(&Model{Effort: "default", EffortOpts: []configChoice{
		{Value: "default", Label: "Default"},
		{Value: "high", Label: "High"},
	}})
	if !ok {
		t.Fatal("effort node missing")
	}
	if ef.Level != ui.EffortAuto || len(ef.Levels) != 2 || ef.Levels[0] != ui.EffortAuto {
		t.Fatalf("effort = %q levels %v, want default drawn as auto", ef.Level, ef.Levels)
	}
}

func TestDetailOverlayTakesTheLayer(t *testing.T) {
	m := &Model{Dir: "/tmp/ws"}
	probe := ui.Text{Common: ui.Common{Key: "detail-probe"}, Text: "probe"}
	h := handlers{detail: probe}
	view := render(m, nil, nil, nil, true, h, nil)
	if view.Layer == nil {
		t.Fatal("detail overlay missing from the layer")
	}
	found := false
	var walk func(tern.Element)
	walk = func(el tern.Element) {
		if el == nil {
			return
		}
		if n := el.Node(); n.Props["key"] == "detail-probe" {
			found = true
		}
		for _, c := range el.Node().Children {
			walk(c)
		}
	}
	walk(view.Layer)
	if !found {
		t.Fatal("detail probe not in the layer tree")
	}
}

func TestBarOrderSendAtRightNoUsageText(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "p/m", ModelOpts: []configChoice{{Value: "p/m", Label: "M"}}, Effort: "high", EffortOpts: []configChoice{{Value: "high", Label: "High"}}, ModeOpts: []configChoice{{Value: "build", Label: "Build"}}, ContextUsed: 240_000, ContextSize: 1_000_000, Cost: 1.234, Draft: "hi"}
	h := handlers{setModel: func(string) {}, setMode: func(string) {}}
	row := barNode(m, h, true).(ui.Row)
	var keys []string
	var modelLabel string
	for _, child := range row.Children {
		switch c := child.(type) {
		case ui.Select:
			keys = append(keys, c.Key)
		case ui.Menu:
			keys = append(keys, c.Key)
		case ui.Row:
			keys = append(keys, c.Key)
			for _, sub := range c.Children {
				if tx, ok := sub.(ui.Text); ok && tx.Key == "model-label" {
					modelLabel = tx.Text
				}
			}
		case ui.Button:
			keys = append(keys, c.Key)
		case ui.Kbd:
			keys = append(keys, c.Key)
		case ui.Text:
			if c.Key == "bar-usage" {
				t.Fatalf("bar must not carry usage text: %v", c.Spans)
			}
		}
	}
	want := "bar-plus,omp.composer.model,omp.composer.mode,context,bar-send"
	if strings.Join(keys, ",") != want {
		t.Fatalf("bar order = %v, want %s", keys, want)
	}
	if modelLabel != "M" {
		t.Fatalf("model button label = %q, want bare model (effort is its own select)", modelLabel)
	}
}

func TestComposerEditorFocusHandler(t *testing.T) {
	var focusedID string
	h := handlers{
		plusPick:    func(string) {},
		focusEditor: func(id string) { focusedID = id },
	}
	col, ok := composerNode(&Model{Dir: "/tmp/ws"}, true, nil, h, false, false).(ui.Col)
	if !ok || len(col.Children) < 1 {
		t.Fatal("composer node shape")
	}
	row, ok := col.Children[0].(ui.Row)
	if !ok || row.Align != ui.AlignStart {
		t.Fatalf("editor row = %T align %v", col.Children[0], row.Align)
	}
	editor, ok := row.Children[0].(ui.Editor)
	if !ok {
		t.Fatalf("editor child = %T", row.Children[0])
	}
	if editor.Common.Grow != 1 || editor.Common.OnFocus == nil {
		t.Fatalf("editor grow %v onFocus %v", editor.Common.Grow, editor.Common.OnFocus != nil)
	}
	editor.Common.OnFocus(&tern.Focus{ID: composerFocusID})
	if focusedID != composerFocusID {
		t.Fatalf("focus id = %q", focusedID)
	}
}

func TestRenderCompletionIsAnchoredPicker(t *testing.T) {
	h := handlers{suggest: func(string) {}, cycleMode: func() {}, plusPick: func(string) {}}
	m := &Model{Dir: "/tmp/ws"}
	m.SetDraft("/h")
	view := render(m, nil, nil, nil, true, h, nil)
	layerNodes, ok := view.Layer.(tern.Nodes)
	if !ok || len(layerNodes) != 1 {
		t.Fatalf("layer = %T", view.Layer)
	}
	pk, ok := layerNodes[0].(ui.Picker)
	if !ok {
		t.Fatalf("layer[0] = %T, want ui.Picker", layerNodes[0])
	}
	if pk.Search != ui.SearchBar || pk.Modal == nil || *pk.Modal {
		t.Fatalf("picker search = %v modal = %v, want bar and not modal", pk.Search, pk.Modal)
	}
	anchor, _ := tern.Marshal(pk.Anchor)
	if !strings.Contains(string(anchor), composerFocusID) || !strings.Contains(string(anchor), `"query":[1,2]`) {
		t.Fatalf("anchor = %s, want caret %q with the /h query range [1,2] for Tern to elide", anchor, composerFocusID)
	}
	if pk.Query == nil || *pk.Query != "h" || pk.Selected != "help" {
		t.Fatalf("query/selected = %v/%q, want h/help", pk.Query, pk.Selected)
	}
	m.SetDraft("hello")
	if view := render(m, nil, nil, nil, true, h, nil); view.Layer != nil {
		t.Fatalf("plain draft layer = %T", view.Layer)
	}
	h.plusOpen = true
	if view := render(m, nil, nil, nil, true, h, nil); view.Layer != nil {
		t.Fatalf("plus menu must live in the bar, not the layer: %T", view.Layer)
	}
	bar := barNode(m, h, true).(ui.Row)
	foundPlus := false
	for _, c := range bar.Children {
		if mm, ok := c.(ui.Menu); ok && mm.Key == "bar-plus" && mm.Open {
			foundPlus = true
		}
	}
	if !foundPlus {
		t.Fatal("plus Menu node not open in bar")
	}
}

func TestEntryKeysStableAndDeduped(t *testing.T) {
	m := &Model{Entries: []Entry{
		{Kind: EntryReply, ID: "msg1", Text: "one"},
		{Kind: EntryReply, ID: "msg1", Text: "two"},
		{Kind: EntryUser, Text: "hi"},
	}}
	nodes := transcript(m, handlers{})
	if len(nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(nodes))
	}
	want := []string{"r-msg1", "r-msg1#2", "u2"}
	for i, w := range want {
		if got := nodeKeyOf(nodes[i]); got != w {
			t.Fatalf("node %d key = %q, want %q", i, got, w)
		}
	}
}

func TestTranscriptCacheInvalidation(t *testing.T) {
	m := &Model{Entries: []Entry{{Kind: EntryReply, ID: "r1", Text: "hi"}}}
	a := transcript(m, handlers{})
	b := transcript(m, handlers{})
	if len(a) != 1 || &a[0] != &b[0] {
		t.Fatal("second transcript call must return the cached nodes")
	}
	m.AddNotice("x")
	c := transcript(m, handlers{})
	if len(c) != 2 {
		t.Fatalf("after mutation nodes = %d, want rebuilt with 2", len(c))
	}
}

func TestSurfaceCSS(t *testing.T) {
	for _, want := range []string{"topencode.notice", "topencode.child.head", "omp.composer.bar", ".sf-place", ".sf-btn-label", "text-overflow: ellipsis", "topencode.composer.send", "order: 10", ".sf-menu-pop", "[data-role='topencode.composer.mode'] .sf-menu-trigger { flex-shrink: 0; }", "[data-role='topencode.composer.model'] .sf-text { min-width: 0; }"} {
		if !strings.Contains(surfaceCSS, want) {
			t.Fatalf("surfaceCSS missing %s", want)
		}
	}
}

func TestQueuePillsDoNotRepeatPromptText(t *testing.T) {
	q := []queuedPrompt{
		{text: "first long prompt", entryID: "queued-1"},
		{text: "second prompt", entryID: "queued-2"},
	}
	row, ok := queueNode(q, handlers{}).(ui.Row)
	if !ok || len(row.Children) != 2 {
		t.Fatalf("queue node = %T", queueNode(q, handlers{}))
	}
	for i, child := range row.Children {
		b, ok := child.(ui.Button)
		if !ok {
			t.Fatalf("pill %d = %T", i, child)
		}
		if want := []string{"1", "2"}[i]; b.Text != want {
			t.Fatalf("pill %d text = %q, want %q", i, b.Text, want)
		}
		if strings.Contains(b.Text, "prompt") {
			t.Fatalf("pill %d repeats the prompt text: %q", i, b.Text)
		}
	}
}

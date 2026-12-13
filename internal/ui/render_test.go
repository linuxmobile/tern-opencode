package ui

import (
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

func TestWelcomeMetaGroupsWrapWhole(t *testing.T) {
	h := handlers{suggest: func(string) {}, cycleMode: func() {}, version: "0.1.0"}
	m := &Model{Dir: "/tmp/ws", Mode: "build"}
	card := welcomeNode(m, h).(ui.Card)
	meta, ok := card.Children[1].(ui.Row)
	if !ok || meta.Role != "topencode.welcome.meta" {
		t.Fatalf("meta row = %T %+v", card.Children[1], card.Children[1])
	}
	if len(meta.Children) != 2 {
		t.Fatalf("meta groups = %d, want 2 whole groups", len(meta.Children))
	}
	for gi, group := range meta.Children {
		row, ok := group.(ui.Row)
		if !ok {
			t.Fatalf("meta[%d] = %T, want Row group", gi, group)
		}
		for _, child := range row.Children {
			if txt, ok := child.(ui.Text); ok && txt.Wrap != ui.WrapNone {
				t.Fatalf("meta[%d] text wraps alone (%+v)", gi, txt.Spans)
			}
		}
	}
	if got := modeSummary("build"); got != "tools per permissions" {
		t.Fatalf("modeSummary(build) = %q", got)
	}
	if got := modeSummary("plan"); got != "read-only · plan first" {
		t.Fatalf("modeSummary(plan) = %q", got)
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
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("styles.css missing %s", want)
		}
	}
}

func TestEntryMessageNodes(t *testing.T) {
	h := handlers{}
	user := entryNode(0, Entry{Kind: EntryUser, Text: "hi"}, h)
	msg, ok := user.(ui.Message)
	if !ok || msg.Side != ui.MessageEnd || msg.Author != "You" {
		t.Fatalf("user node = %T %+v", user, msg)
	}
	reply := entryNode(1, Entry{Kind: EntryReply, Text: "hello", Streaming: true}, h)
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

func TestBarNodeHasNoCwdText(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "p/m"}
	h := handlers{plusToggle: func() {}, plusPick: func(string) {}, setModel: func(string) {}, setMode: func(string) {}, setEffort: func(string) {}}
	row, ok := barNode(m, h).(ui.Row)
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
	h := handlers{setModel: func(string) {}, setMode: func(string) {}, setEffort: func(string) {}}
	row := barNode(m, h).(ui.Row)
	found := false
	for _, child := range row.Children {
		if btn, ok := child.(ui.Button); ok && btn.Key == "omp.composer.model" {
			found = true
			if btn.Text != "y-z-long-model" {
				t.Fatalf("label = %q, want shortened id", btn.Text)
			}
		}
	}
	if !found {
		t.Fatal("model button missing")
	}
}

func TestBarOrderAndUsageSegment(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "p/m", ModelOpts: []configChoice{{Value: "p/m", Label: "M"}}, Effort: "high", EffortOpts: []configChoice{{Value: "high", Label: "High"}}, ModeOpts: []configChoice{{Value: "build", Label: "Build"}}, ContextUsed: 240_000, ContextSize: 1_000_000, Cost: 1.234}
	h := handlers{setModel: func(string) {}, setMode: func(string) {}, setEffort: func(string) {}}
	row := barNode(m, h).(ui.Row)
	var keys []string
	var usage, modelLabel string
	for _, child := range row.Children {
		switch c := child.(type) {
		case ui.Select:
			keys = append(keys, c.Key)
		case ui.Button:
			keys = append(keys, c.Key)
			if c.Key == "omp.composer.model" {
				modelLabel = c.Text
			}
		case ui.Text:
			if c.Key == "bar-usage" && len(c.Spans) > 0 {
				usage = c.Spans[0].T
			}
		}
	}
	want := "bar-plus,omp.composer.model,omp.composer.mode"
	if strings.Join(keys, ",") != want {
		t.Fatalf("bar order = %v, want %s", keys, want)
	}
	if modelLabel != "M · High" {
		t.Fatalf("model button label = %q, want model · effort combined", modelLabel)
	}
	if usage != "24% · 240k/1M · $1.23" {
		t.Fatalf("usage = %q", usage)
	}

	bare := &Model{Dir: "/tmp/ws", Mode: "build", Model: "p/m"}
	row2 := barNode(bare, h).(ui.Row)
	for _, child := range row2.Children {
		if txt, ok := child.(ui.Text); ok && txt.Key == "bar-usage" {
			t.Fatalf("usage segment without data: %+v", txt.Spans)
		}
	}
}

func TestWelcomeShowsModelLine(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "anthropic/claude-opus-5", Effort: "xhigh"}
	h := handlers{cycleMode: func() {}, suggest: func(string) {}}
	card := welcomeNode(m, h).(ui.Card)
	found := ""
	for _, child := range card.Children {
		row, ok := child.(ui.Row)
		if !ok || row.Key != "meta" {
			continue
		}
		for _, g := range row.Children {
			grp, ok := g.(ui.Row)
			if !ok || grp.Key != "meta-model" || len(grp.Children) == 0 {
				continue
			}
			if txt, ok := grp.Children[0].(ui.Text); ok && len(txt.Spans) > 0 {
				found = txt.Spans[0].T
			}
		}
	}
	if found != "claude-opus-5" {
		t.Fatalf("welcome model line = %q", found)
	}
}

func TestComposerEditorFocusHandler(t *testing.T) {
	var focusedID string
	h := handlers{
		plusToggle:  func() {},
		plusPick:    func(string) {},
		focusEditor: func(id string) { focusedID = id },
	}
	col, ok := composerNode(&Model{Dir: "/tmp/ws"}, true, nil, h, false).(ui.Col)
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

func TestRenderCompletionIsOverlay(t *testing.T) {
	h := handlers{suggest: func(string) {}, cycleMode: func() {}, plusToggle: func() {}, plusPick: func(string) {}}
	m := &Model{Dir: "/tmp/ws"}
	m.SetDraft("/h")
	view := render(m, nil, nil, nil, true, h, nil)
	layerNodes, ok := view.Layer.(tern.Nodes)
	if !ok || len(layerNodes) != 1 {
		t.Fatalf("layer = %T", view.Layer)
	}
	overlay, ok := layerNodes[0].(ui.Overlay)
	if !ok {
		t.Fatalf("layer[0] = %T", layerNodes[0])
	}
	if overlay.Role != "topencode.complete" {
		t.Fatalf("overlay role = %q", overlay.Role)
	}
	m.SetDraft("hello")
	if view := render(m, nil, nil, nil, true, h, nil); view.Layer != nil {
		t.Fatalf("plain draft layer = %T", view.Layer)
	}
	h.plusOpen = true
	if view := render(m, nil, nil, nil, true, h, nil); view.Layer == nil {
		t.Fatal("plus menu layer missing")
	}
}

func TestSurfaceCSS(t *testing.T) {
	for _, want := range []string{"topencode.notice", "topencode.child.head", ".sf-in-end", "omp.composer.bar", ".sf-place", ".sf-select-v", "text-overflow: ellipsis"} {
		if !strings.Contains(surfaceCSS, want) {
			t.Fatalf("surfaceCSS missing %s", want)
		}
	}
}

package ui

import (
	"strings"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestWelcomeNode(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Model: "opencode-go/free", Mode: "build", ContextUsed: 5, ContextSize: 100}
	el := welcomeNode(m, handlers{suggest: func(string) {}, cycleMode: func() {}, version: "0.1.0"})
	card, ok := el.(ui.Card)
	if !ok {
		t.Fatalf("welcome node type %T", el)
	}
	if card.Role != "omp.welcome" {
		t.Fatalf("welcome role = %q", card.Role)
	}
	var sawSuggestions, sawLogo bool
	for _, child := range card.Children {
		if _, ok := child.(ui.Suggestions); ok {
			sawSuggestions = true
		}
		if col, ok := child.(ui.Col); ok {
			for _, c := range col.Children {
				if txt, ok := c.(ui.Text); ok {
					for _, sp := range txt.Spans {
						if sp.T == openCodeLogo {
							sawLogo = true
						}
					}
				}
			}
		}
	}
	if !sawSuggestions || !sawLogo {
		t.Fatalf("welcome: suggestions=%v logo=%v", sawSuggestions, sawLogo)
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

func TestSurfaceCSS(t *testing.T) {
	for _, want := range []string{"topencode.notice", "topencode.child.head"} {
		if !strings.Contains(surfaceCSS, want) {
			t.Fatalf("surfaceCSS missing %s", want)
		}
	}
}

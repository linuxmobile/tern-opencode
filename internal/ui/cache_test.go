package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	server "github.com/linuxmobile/tern-opencode/internal/server"
)

func findElapsed(el tern.Element) *ui.Elapsed {
	switch n := el.(type) {
	case ui.Elapsed:
		return &n
	case ui.Overlay:
		for _, c := range n.Children {
			if got := findElapsed(c); got != nil {
				return got
			}
		}
	case ui.Scroll:
		for _, c := range n.Children {
			if got := findElapsed(c); got != nil {
				return got
			}
		}
	case ui.Col:
		for _, c := range n.Children {
			if got := findElapsed(c); got != nil {
				return got
			}
		}
	case ui.Row:
		for _, c := range n.Children {
			if got := findElapsed(c); got != nil {
				return got
			}
		}
	}
	return nil
}

func countKind(el tern.Element, counts map[string]int) {
	switch n := el.(type) {
	case ui.Stats:
		counts["stats"]++
	case ui.Chart:
		counts["chart"]++
	case ui.Table:
		counts["table"]++
	case ui.Meter:
		counts["meter"]++
	case ui.Overlay:
		for _, c := range n.Children {
			countKind(c, counts)
		}
	case ui.Scroll:
		for _, c := range n.Children {
			countKind(c, counts)
		}
	case ui.Col:
		for _, c := range n.Children {
			countKind(c, counts)
		}
	case ui.Row:
		for _, c := range n.Children {
			countKind(c, counts)
		}
	case ui.Card:
		counts["card"]++
		for _, c := range n.Children {
			countKind(c, counts)
		}
	}
}

func stepUsage(input, read, write int64) server.TokenUsage {
	var u server.TokenUsage
	u.Input = input
	u.Output = 10
	u.Cache.Read = read
	u.Cache.Write = write
	return u
}

func TestAddStepTokensTotalsAndHistory(t *testing.T) {
	m := &Model{}
	m.addStepTokens(stepUsage(100, 900, 0), 1000)
	m.addStepTokens(stepUsage(50, 0, 950), 2000)
	if m.TokInput != 150 || m.CacheRead != 900 || m.CacheWrite != 950 {
		t.Fatalf("totals = in %d read %d write %d", m.TokInput, m.CacheRead, m.CacheWrite)
	}
	if m.LastRead != 0 || m.LastWrite != 950 || m.LastAtMs != 2000 {
		t.Fatalf("last = read %d write %d at %d", m.LastRead, m.LastWrite, m.LastAtMs)
	}
	if got := m.sessionHitPct(); got < 44.9 || got > 45.1 {
		t.Fatalf("session hit = %v, want ~45", got)
	}
	for i := 0; i < 10; i++ {
		m.addStepTokens(stepUsage(1, 1, 0), int64(3000+i))
	}
	if len(m.CacheHistory) != 8 {
		t.Fatalf("history len = %d, want cap 8", len(m.CacheHistory))
	}
	if m.CacheHistory[7].AtMs != 3009 {
		t.Fatalf("newest history at = %d, want 3009", m.CacheHistory[7].AtMs)
	}
}

func TestSnapshotCacheSumsAndCompaction(t *testing.T) {
	m := &Model{}
	buildSnapshot(m, []server.Message{
		{ID: "a", Type: "assistant", Time: struct {
			Created   int64 `json:"created"`
			Completed int64 `json:"completed"`
		}{Created: 100, Completed: 200}, Tokens: stepUsage(100, 900, 0)},
		{ID: "c", Type: "compaction", Status: "completed", Time: struct {
			Created   int64 `json:"created"`
			Completed int64 `json:"completed"`
		}{Created: 300, Completed: 400}},
	})
	if m.CacheRead != 900 || m.LastAtMs != 200 {
		t.Fatalf("cache read %d last at %d", m.CacheRead, m.LastAtMs)
	}
	if m.CompactedAtMs != 400 || m.CompactedFrom != 1010 {
		t.Fatalf("compacted at %d from %d, want 400/1010", m.CompactedAtMs, m.CompactedFrom)
	}
	m.ContextUsed = 510
	m.addStepTokens(stepUsage(10, 500, 0), 500)
	if m.CompactedTo != 510 {
		t.Fatalf("compacted to = %d, want post-step context 510", m.CompactedTo)
	}
}

func TestCacheStageTransitions(t *testing.T) {
	m := &Model{LastAtMs: 1_000_000}
	cases := []struct {
		now  int64
		want string
	}{
		{1_100_000, "warm"},
		{1_270_000, "expiring"},
		{1_300_000, "cold"},
	}
	for _, tc := range cases {
		stage, _ := cacheStage(m, 300, tc.now)
		if stage != tc.want {
			t.Fatalf("at %d stage = %q, want %q", tc.now, stage, tc.want)
		}
	}
	if stage, _ := cacheStage(m, 0, 1_100_000); stage != "unknown" {
		t.Fatalf("no-ttl stage = %q, want unknown", stage)
	}
	m.CompactedAtMs = 2_000_000
	if stage, _ := cacheStage(m, 300, 1_100_000); stage != "compacted" {
		t.Fatalf("compacted stage = %q", stage)
	}
}

func TestCacheTTLSeconds(t *testing.T) {
	if got := cacheTTLSeconds("anthropic/claude-x", ""); got != 300 {
		t.Fatalf("anthropic ttl = %d, want 300", got)
	}
	if got := cacheTTLSeconds("openai/gpt-x", ""); got != 0 {
		t.Fatalf("openai ttl = %d, want 0 (unknown)", got)
	}
	if got := cacheTTLSeconds("openai/gpt-x", "3600"); got != 3600 {
		t.Fatalf("override ttl = %d, want 3600", got)
	}
	if got := cacheTTLSeconds("anthropic/claude-x", "junk"); got != 300 {
		t.Fatalf("invalid override ttl = %d, want 300 fallback", got)
	}
	if got := cacheTTLSeconds("opencode-go/claude-haiku-5-5", ""); got != 300 {
		t.Fatalf("go claude ttl = %d, want 300", got)
	}
	if got := cacheTTLSeconds("openrouter/anthropic/claude-fable-5.2", ""); got != 300 {
		t.Fatalf("openrouter claude ttl = %d, want 300", got)
	}
	if got := cacheTTLSeconds("opencode/muse-ember-1.1-free", ""); got != 0 {
		t.Fatalf("muse ttl = %d, want 0 (unknown)", got)
	}
}

func TestCacheButtonLabels(t *testing.T) {
	noData := &Model{Model: "anthropic/claude-x"}
	if btn := cacheButton(noData, handlers{}); btn != nil {
		t.Fatalf("button without cache data = %T, want nil", btn)
	}
	now := timeNowMs()
	warm := &Model{Model: "anthropic/claude-x", LastAtMs: now, LastRead: 900, LastInput: 100}
	btn, ok := cacheButton(warm, handlers{}).(ui.Button)
	if !ok {
		t.Fatalf("button = %T, want ui.Button", cacheButton(warm, handlers{}))
	}
	if !strings.Contains(btn.Text, "90.0%") || btn.Text == "⛁ cold" {
		t.Fatalf("warm button = %q, want countdown + 90.0%%", btn.Text)
	}
	cold := &Model{Model: "anthropic/claude-x", LastAtMs: now - 301_000, LastRead: 900, LastInput: 100}
	btn = cacheButton(cold, handlers{}).(ui.Button)
	if btn.Text != "⛁ cold" {
		t.Fatalf("cold button = %q, want ⛁ cold", btn.Text)
	}
	unknown := &Model{Model: "openai/gpt-x", LastAtMs: now, LastRead: 900, LastInput: 100}
	btn = cacheButton(unknown, handlers{}).(ui.Button)
	if btn.Text != "⛁ 90.0%" {
		t.Fatalf("unknown-ttl button = %q, want ⛁ 90.0%%", btn.Text)
	}
	// The context button stays pure: cache-only data never draws it.
	if contextButton(warm, handlers{}) != nil {
		t.Fatal("context button drew from cache-only data")
	}
}

func TestUsageCommandOpensCacheSheet(t *testing.T) {
	app := testApp()
	app.model.Model = "anthropic/claude-x"
	app.model.LastAtMs = timeNowMs()
	app.model.addStepTokens(stepUsage(100, 900, 0), app.model.LastAtMs)
	before := len(app.model.Entries)
	if err := app.runLocal("usage", ""); err != nil {
		t.Fatal(err)
	}
	if !app.cacheOpen || app.contextOpen {
		t.Fatal("/usage did not open the cache sheet alone")
	}
	if len(app.model.Entries) != before {
		t.Fatalf("/usage added a transcript entry (%d -> %d), want floating sheet only", before, len(app.model.Entries))
	}
	app.mu.Lock()
	node := app.cacheNodeLocked()
	app.mu.Unlock()
	ov, ok := node.(ui.Overlay)
	if !ok || ov.Common.Key != "cache" {
		t.Fatalf("cache node = %T key %q, want Overlay cache", node, ov.Common.Key)
	}
	if findElapsed(node) == nil {
		t.Fatal("cache sheet has no Tern-clocked elapsed countdown")
	}
	if findElapsed(node).Age >= 0 {
		t.Fatalf("elapsed age = %v, want negative countdown for a warm anthropic cache", findElapsed(node).Age)
	}
	if ov.Common.Actions == nil || ov.Common.Actions.Outside != "close" {
		t.Fatalf("overlay actions = %+v, want outside close wired on the wire", ov.Common.Actions)
	}
	if ov.Common.OnAction["close"] == nil {
		t.Fatal("overlay has no close handler for the outside action")
	}
	h := handlers{cache: node}
	view := render(&app.model, nil, nil, nil, true, h, nil)
	nodes, ok := view.Layer.(tern.Nodes)
	if !ok || len(nodes) != 1 {
		t.Fatalf("layer = %T, want one cache node", view.Layer)
	}
	app.closeCacheSheet()
	app.mu.Lock()
	closed := app.cacheOpen
	app.mu.Unlock()
	if closed {
		t.Fatal("closeCacheSheet left the sheet open")
	}
}

func TestContextCommandOpensContextSheet(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.ctx.snap = snapshotFromUsage(fakeCtxUsage(), 0)
	if err := app.runLocal("context", ""); err != nil {
		t.Fatal(err)
	}
	if !app.contextOpen || app.cacheOpen {
		t.Fatal("/context did not open the context sheet alone")
	}
	app.mu.Lock()
	node := app.contextNodeLocked()
	app.mu.Unlock()
	ov, ok := node.(ui.Overlay)
	if !ok || ov.Common.Key != "context" {
		t.Fatalf("context node = %T key %q, want Overlay context", node, ov.Common.Key)
	}
	app.closeContextSheet()
	if app.contextOpen {
		t.Fatal("closeContextSheet left the sheet open")
	}
}

func TestPublishCacheStateFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOPENCODE_USAGE_PANE_DIR", dir)
	t.Setenv("TERN_PANE", "42")
	t.Setenv("TERN_WINDOW_PANE", "")
	app := testApp()
	app.model.Model = "anthropic/claude-x"
	app.model.Title = "My session"
	app.model.ContextUsed = 1000
	now := timeNowMs()
	app.model.addStepTokens(stepUsage(100, 900, 0), now)
	app.catalogModels = []catalogModel{{
		ProviderID: "anthropic", ID: "claude-x",
		Cost: []catalogCost{{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}},
	}}
	app.publishCacheState()
	raw, err := os.ReadFile(filepath.Join(dir, "42.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st cacheStateFile
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if st.V != 1 || st.Pane != "42" || st.Stage != "warm" || st.Last.HitPct != 90 {
		t.Fatalf("state = %+v", st)
	}
	if st.TTLms != 300_000 || st.ExpiresAt != now+300_000 {
		t.Fatalf("ttl/expires = %d/%d, want 300000/%d", st.TTLms, st.ExpiresAt, now+300_000)
	}
	if !st.Priced || st.RewriteCost <= 0 {
		t.Fatalf("rewrite cost = %v priced %v, want priced estimate", st.RewriteCost, st.Priced)
	}
	if st.Saved <= 0 || st.ColdAdvice != "" {
		t.Fatalf("saved = %v coldAdvice = %q, want saved estimate and no cold advice while warm", st.Saved, st.ColdAdvice)
	}
	app.deleteCacheState()
	if _, err := os.Stat(filepath.Join(dir, "42.json")); !os.IsNotExist(err) {
		t.Fatalf("state file remains after delete: %v", err)
	}
}

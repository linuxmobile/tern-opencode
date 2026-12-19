package ui

import (
	"encoding/json"
	"strings"
	"testing"

	server "github.com/linuxmobile/tern-opencode/internal/server"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func fakeCtxUsage() *server.ContextUsage {
	u := &server.ContextUsage{
		SessionID:      "ses_1",
		EstimatedTotal: 11_000,
	}
	u.Window.Measured = 11_000
	u.Window.Limit = 200_000
	u.Window.CompactionTrigger = 170_000
	u.Cache.Last = server.ContextCacheSplit{Input: 500, CacheRead: 10_000, CacheWrite: 500}
	u.Cache.Session = server.ContextCacheSplit{Input: 2_000, CacheRead: 18_000, CacheWrite: 1_000}
	u.Buckets = []server.ContextBucket{
		{ID: "shell", Tokens: 5_600, Count: 3, Items: []server.ContextItem{
			{ID: "i1", Label: "cargo test", Tokens: 3_000, Chars: 9_000, Ref: &server.ContextRef{Kind: "part", MessageID: "m1", PartID: "p1"}},
			{ID: "i2", Label: "rg foo", Tokens: 2_600, Chars: 8_000, Ref: &server.ContextRef{Kind: "part", MessageID: "m2", PartID: "p2"}},
		}},
		{ID: "reasoning", Tokens: 3_000, Count: 2, Items: []server.ContextItem{
			{ID: "i3", Label: "Thinking", Tokens: 3_000, Chars: 0, Ref: &server.ContextRef{Kind: "part", MessageID: "m1", PartID: "p3"}},
		}},
		{ID: "files", Tokens: 1_200, Count: 1, Items: []server.ContextItem{
			{ID: "i4", Label: "/ws/main.go", Tokens: 1_200, Chars: 4_000, Ref: &server.ContextRef{Kind: "part", MessageID: "m3", PartID: "p4"}},
		}},
		{ID: "chat", Tokens: 400, Count: 1, Items: []server.ContextItem{
			{ID: "i5", Label: "hello there", Tokens: 400, Chars: 1_500, Ref: &server.ContextRef{Kind: "message", MessageID: "m0"}},
		}},
		{ID: "baseline", Tokens: 452, Count: 1, Items: []server.ContextItem{
			{ID: "sys:0", Label: "Base harness prompt", Tokens: 452, Chars: 1_808, Ref: &server.ContextRef{Kind: "system", Source: "core/system"}},
		}},
		{ID: "cm_catalog", Tokens: 348, Count: 1, Items: []server.ContextItem{
			{ID: "tools", Label: "Tool definitions (3)", Tokens: 348, Chars: 1_200, Ref: &server.ContextRef{Kind: "tools"}},
		}},
	}
	u.Steps = []server.ContextStep{
		{Prompt: 6_000, Input: 6_000, Delta: 6_000, Primary: "baseline"},
		{Prompt: 9_000, Input: 500, CacheRead: 8_500, Delta: 3_000, Primary: "shell"},
		{Prompt: 11_000, Input: 500, CacheRead: 10_000, Delta: 2_000, Primary: "reasoning"},
	}
	return u
}

func TestSnapshotFromUsage(t *testing.T) {
	snap := snapshotFromUsage(fakeCtxUsage(), 0)
	if snap.Measured != 11_000 || snap.Limit != 200_000 || !snap.HasPct || snap.UsagePct != 6 {
		t.Fatalf("window = measured %d limit %d pct %d has %v", snap.Measured, snap.Limit, snap.UsagePct, snap.HasPct)
	}
	if len(snap.Session) != 4 || len(snap.Setup) != 2 {
		t.Fatalf("split = session %d setup %d, want 4/2", len(snap.Session), len(snap.Setup))
	}
	if snap.SessionSum != 10_200 || snap.SetupSum != 800 {
		t.Fatalf("sums = %d/%d, want 10200/800", snap.SessionSum, snap.SetupSum)
	}
	if snap.CachePct != 91 || snap.SessCachePct < 85.6 || snap.SessCachePct > 85.8 {
		t.Fatalf("cache pct last %d session %.2f", snap.CachePct, snap.SessCachePct)
	}
	if snap.Buckets[0].ID != "shell" {
		t.Fatalf("buckets not sorted desc: %+v", snap.Buckets[0])
	}
	if len(snap.SmallSet) != 0 {
		t.Fatalf("small set = %v, want empty (every bucket exceeds 1.8%%)", snap.SmallSet)
	}
}

func TestSnapshotMismatchSuppresses(t *testing.T) {
	u := fakeCtxUsage()
	u.EstimatedTotal = 1_000_000
	for i := range u.Buckets {
		u.Buckets[i].Tokens *= 100
	}
	snap := snapshotFromUsage(u, 0)
	if !snap.Suppressed || snap.Reconcile != "mismatch" {
		t.Fatalf("reconcile = %q suppressed %v, want mismatch", snap.Reconcile, snap.Suppressed)
	}
	for _, b := range snap.Buckets {
		if b.DisplayTok != 0 {
			t.Fatalf("mismatch displayTok = %d, want 0", b.DisplayTok)
		}
	}
}

func TestCtxFmtTokAndPct(t *testing.T) {
	cases := map[int64]string{452: "452", 705_000: "705k", 4_194_304: "4.2M", 1_800_000: "1.8M", 1_850_000: "1.85M", 20_000_000: "20M"}
	for in, want := range cases {
		if got := ctxFmtTok(in); got != want {
			t.Errorf("ctxFmtTok(%d) = %q, want %q", in, got, want)
		}
	}
	if ctxFmtPct(0.99) != "99%" || ctxFmtPct(0.0005) != "<0.1%" || ctxFmtPct(0) != "0%" {
		t.Fatalf("pct formats wrong")
	}
}

func TestContextSheetHasGraphics(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.ctx.snap = snapshotFromUsage(fakeCtxUsage(), 0)
	app.contextOpen = true
	app.mu.Lock()
	node := app.contextNodeLocked()
	app.mu.Unlock()
	counts := map[string]int{}
	countKind(node, counts)
	if counts["meter"] < 2 || counts["chart"] < 1 || counts["card"] < 6 {
		t.Fatalf("sheet graphics = %v, want ring+rail meters, temporal chart, map tiles and bucket cards", counts)
	}
	ov, ok := node.(ui.Overlay)
	if !ok || ov.Common.Key != "context" {
		t.Fatalf("node = %T key %q, want context overlay", node, ov.Common.Key)
	}
}

func TestCtxMapTilesStretchToTallest(t *testing.T) {
	app := testApp()
	col, ok := app.ctxMapLocked(snapshotFromUsage(fakeCtxUsage(), 0)).(ui.Col)
	if !ok || len(col.Children) != 2 {
		t.Fatalf("map node = %T, want col(title,row)", col)
	}
	row, ok := col.Children[1].(ui.Row)
	if !ok || row.Common.Key != "ctx-map-row" || !row.Wrap || row.Align != ui.AlignStretch {
		t.Fatalf("map row = %+v, want wrapping stretch row", row)
	}
	if len(row.Children) == 0 {
		t.Fatal("map row has no tiles")
	}
	for _, kid := range row.Children {
		card, ok := kid.(ui.Card)
		if !ok {
			t.Fatalf("tile = %T, want card", kid)
		}
		raw, _ := json.Marshal(card.Common.Min)
		if string(raw) != `{"w":"16ch"}` {
			t.Fatalf("tile %s min = %s, want w16ch with no fixed height", card.Common.Key, raw)
		}
	}
}

func fakeCtxRaw() *server.ContextRaw {
	return &server.ContextRaw{
		SessionID:      "ses_1",
		MeasuredPrompt: 11_000,
		Parts: []server.ContextRawPart{
			{Index: 0, Slot: "system", Wire: "system[0]", Role: "system", Category: "baseline", Title: "Base harness prompt", Chars: 1808, Tokens: 452, Text: "You are an agent.", Ref: &server.ContextRef{Kind: "system", Source: "core/system"}},
			{Index: 1, Slot: "tools", Wire: "tools.definitions[]", Role: "tools", Category: "cm_catalog", Title: "Tool definitions (3)", Chars: 1200, Tokens: 348, OffsetTokens: 452, Text: "tool schemas", Ref: &server.ContextRef{Kind: "tools"}},
			{Index: 2, Slot: "messages", Wire: "messages[0]", Role: "user", Category: "chat", Title: "hello there", Chars: 1500, Tokens: 400, OffsetTokens: 800, Ref: &server.ContextRef{Kind: "message", MessageID: "m0"}},
			{Index: 3, Slot: "messages", Wire: "messages[1].tool[0]", Role: "assistant", Category: "shell", Title: "cargo test", Chars: 9000, Tokens: 3000, OffsetTokens: 1200, Ref: &server.ContextRef{Kind: "part", MessageID: "m1", PartID: "p1", ToolName: "bash"}},
		},
	}
}

func TestCtxDimmedSelection(t *testing.T) {
	snap := &ctxSnap{SmallSet: map[string]bool{"mcp": true}}
	app := testApp()
	app.ctx.selCat = "shell"
	if !app.ctxActiveCat(snap, "shell") || app.ctxActiveCat(snap, "files") || !app.ctxDimmed(snap, "files") {
		t.Fatal("selection dimming wrong for direct category")
	}
	app.ctx.selCat = "__small"
	if !app.ctxActiveCat(snap, "mcp") || app.ctxActiveCat(snap, "files") {
		t.Fatal("small-group activation wrong")
	}
	app.ctx.selCat = "mcp"
	if !app.ctxActiveCat(snap, ctxSmallKey) || app.ctxDimmed(snap, ctxSmallKey) {
		t.Fatal("small tile should stay active for a small bucket")
	}
	app.ctx.selCat = ""
	if app.ctxDimmed(snap, "files") {
		t.Fatal("nothing dimmed without a selection")
	}
}

func TestLedgerSelectionDimsAndFolds(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.ctx.selCat = "shell"
	snap := snapshotFromUsage(fakeCtxUsage(), 0)
	app.ctx.ledger = map[string]ctxLedgerLink{}
	sec := app.ctxLedgerSectionLocked(snap, "Session", snap.Session, snap.SessionSum, true)
	col, ok := sec.(ui.Col)
	if !ok || len(col.Children) != 2 {
		t.Fatalf("section = %T, want head+ledger col", sec)
	}
	body, ok := col.Children[1].(ui.Col)
	if !ok {
		t.Fatalf("ledger body = %T, want ui.Col of bucket cards", col.Children[1])
	}
	var shell, files *ui.Card
	for _, ch := range body.Children {
		if c, ok := ch.(ui.Card); ok && c.Key == "bucket-shell" {
			cc := c
			shell = &cc
		}
		if c, ok := ch.(ui.Card); ok && c.Key == "bucket-files" {
			cc := c
			files = &cc
		}
	}
	if shell == nil || files == nil {
		t.Fatalf("bucket cards missing: shell=%v files=%v", shell != nil, files != nil)
	}
	if !shell.Collapsible || shell.Collapsed || !shell.Selected {
		t.Fatalf("shell card = collapsible %v collapsed %v selected %v, want open native fold", shell.Collapsible, shell.Collapsed, shell.Selected)
	}
	if shell.Tone != ctxMeta("shell").Tone {
		t.Fatalf("active bucket tone = %v, want category tone", shell.Tone)
	}
	if !files.Collapsed {
		t.Fatal("files card should start collapsed")
	}
	if files.Tone != ui.ToneMuted {
		t.Fatalf("inactive bucket tone = %v, want muted", files.Tone)
	}
	if len(shell.Children) != 1 {
		t.Fatalf("shell body = %d children, want drilldown col", len(shell.Children))
	}
	drill, ok := shell.Children[0].(ui.Col)
	if !ok || len(drill.Children) == 0 {
		t.Fatalf("drilldown body = %T, want item rows col", shell.Children[0])
	}
	first, ok := drill.Children[0].(ui.Row)
	if !ok {
		t.Fatalf("drilldown item = %T, want ui.Row", drill.Children[0])
	}
	lbl, ok := first.Children[0].(ui.Text)
	if !ok || len(lbl.Spans) < 2 || !strings.Contains(lbl.Spans[1].T, "cargo test") {
		t.Fatalf("drilldown label = %+v, want guide-prefixed item", first.Children[0])
	}
	if first.Common.Role != "topencode.context.item" || first.Common.OnClick == nil {
		t.Fatal("drilldown item should be a clickable Raw row")
	}
}

func TestCtxHoverCSSCoversChartBars(t *testing.T) {
	css := ctxHoverCSS()
	for _, want := range []string{
		"[title^='Shell ·']",
		"[data-role='topencode.context.added'] span.b",
		"[data-id$='bucket-shell']:hover",
		"filter: grayscale(1)",
		"opacity .18s ease .25s",
		".sf-card[data-role='topencode.context.bucket']",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("hover css missing %q", want)
		}
	}
	if !strings.Contains(surfaceCSS, "topencode.context.added") {
		t.Fatal("surface sheet does not carry the hover rules")
	}
}

func TestFindCtxRawPart(t *testing.T) {
	parts := fakeCtxRaw().Parts
	sysItem := &server.ContextItem{Label: "Base harness prompt", Ref: &server.ContextRef{Kind: "system", Source: "core/system"}}
	if got := findCtxRawPart(parts, sysItem, "baseline"); got != 0 {
		t.Fatalf("system match = %d, want 0", got)
	}
	toolItem := &server.ContextItem{Label: "cargo test", Ref: &server.ContextRef{Kind: "part", MessageID: "m1", PartID: "p1", ToolName: "bash"}}
	if got := findCtxRawPart(parts, toolItem, "shell"); got != 3 {
		t.Fatalf("tool match = %d, want 3", got)
	}
	if got := findCtxRawPart(parts, nil, ""); got != 0 {
		t.Fatalf("nil match = %d, want 0", got)
	}
}

func TestRawContextNode(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	app.rawOpen = true
	app.ctx.raw = fakeCtxRaw()
	app.ctx.rawSid = "ses_1"
	app.ctx.rawSel = 3
	app.ctx.part = &ctxPartDetail{Tool: true, InText: "{}", OutText: "ok", InTok: 10, OutTok: 20, Meta: "bash"}
	app.ctx.partPos = 3
	app.mu.Lock()
	node := app.rawContextNodeLocked()
	app.mu.Unlock()
	ov, ok := node.(ui.Overlay)
	if !ok || !ov.Modal {
		t.Fatalf("raw node = %T modal %v, want modal overlay", node, ov.Modal)
	}
	if ov.Common.Key != "context-raw" {
		t.Fatalf("raw key = %q", ov.Common.Key)
	}
	col, ok := ov.Children[0].(ui.Col)
	if !ok || len(col.Children) != 1 {
		t.Fatalf("overlay body = %T, want one col", ov.Children[0])
	}
	body, ok := col.Children[0].(ui.Col)
	if !ok || len(body.Children) != 4 {
		t.Fatalf("raw body = %T, want filter/tape/readout/main col", col.Children[0])
	}
	main := body.Children[3].(ui.Row)
	rail, ok := main.Children[0].(ui.Table)
	if !ok {
		t.Fatalf("rail = %T, want ui.Table", main.Children[0])
	}
	var names []string
	for _, r := range rail.Rows {
		if cell, ok := r.Cells["name"].(ui.TextCell); ok {
			names = append(names, cell.Text.String())
		}
	}
	joined := strings.Join(names, "|")
	for _, want := range []string{"cargo test", "Base harness prompt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rail rows %q missing %q", joined, want)
		}
	}
	if rail.Selected != "p:3" {
		t.Fatalf("rail selected = %q, want p:3", rail.Selected)
	}
}

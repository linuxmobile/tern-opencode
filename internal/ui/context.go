package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	server "github.com/linuxmobile/tern-opencode/internal/server"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

const ctxUpgradeMsg = "Context breakdown requires a newer OpenCode server. Upgrade your server and retry."
const ctxNoServiceMsg = "Context breakdown needs the shared OpenCode service."
const ctxSmallKey = "__small"

var ctxKnownCats = map[string]bool{
	"compaction": true, "codemode": true, "files": true, "shell": true,
	"agents": true, "media": true, "skills": true, "agents_global": true,
	"agents_local": true, "mcp": true, "cm_catalog": true, "baseline": true,
	"reasoning": true, "chat": true, "notices": true,
}

var ctxSessionCats = map[string]bool{
	"compaction": true, "shell": true, "agents": true, "codemode": true,
	"files": true, "media": true, "chat": true, "reasoning": true, "notices": true,
}

var ctxSetupCats = map[string]bool{
	"skills": true, "cm_catalog": true, "mcp": true,
	"agents_local": true, "agents_global": true, "baseline": true,
}

type ctxCatMeta struct {
	Label string
	Short string
	Icon  ui.IconName
	Tone  ui.Tone
	Token string
}

var ctxCatMetas = map[string]ctxCatMeta{
	"shell":         {"Shell", "Shell", ui.IconTerminal, ui.ToneSuccess, "success"},
	"agents":        {"Subagents", "Subagents", ui.IconUsers, ui.ToneAccent, "accent"},
	"codemode":      {"Code Mode", "Code Mode", ui.IconCode, ui.ToneMuted, "muted"},
	"files":         {"Files", "Files", ui.IconFile, ui.ToneInfo, "info"},
	"skills":        {"Skills", "Skills", ui.IconSparkle, ui.ToneAccent, "accent"},
	"agents_global": {"AGENTS.md (global)", "Global AGENTS", ui.IconGlobe, ui.ToneWarning, "warning"},
	"agents_local":  {"AGENTS.md (project)", "Project AGENTS", ui.IconFolder, ui.ToneWarning, "warning"},
	"mcp":           {"MCP instructions", "MCP", ui.IconPlug, ui.ToneAccent, "accent"},
	"cm_catalog":    {"Tool catalog", "Catalog", ui.IconList, ui.ToneInfo, "info"},
	"baseline":      {"System", "System", ui.IconSliders, ui.ToneMuted, "muted"},
	"chat":          {"Messages", "Messages", ui.IconMessage, ui.ToneMuted, "muted"},
	"reasoning":     {"Thinking", "Thinking", ui.IconBrain, ui.ToneWarning, "warning"},
	"media":         {"Images", "Images", ui.IconImage, ui.ToneWarning, "warning"},
	"compaction":    {"Checkpoint", "Checkpoint", ui.IconBox, ui.ToneMuted, "muted"},
	"notices":       {"Notices", "Notices", ui.IconInfo, ui.ToneMuted, "muted"},
	"unattributed":  {"Unattributed", "Unattributed", ui.IconMore, ui.ToneMuted, "muted"},
	"free":          {"Free", "Free", ui.IconMore, ui.ToneMuted, "muted"},
	"reserve":       {"Reserve", "Reserve", ui.IconClock, ui.ToneWarning, "warning"},
}

func ctxMeta(id string) ctxCatMeta {
	if m, ok := ctxCatMetas[id]; ok {
		return m
	}
	return ctxCatMetas["unattributed"]
}

// ctxFmtTok formats a token count the context plugin's way.
func ctxFmtTok(n int64) string {
	abs := n
	sign := ""
	if abs < 0 {
		sign = "-"
		abs = -abs
	}
	switch {
	case abs >= 1_000_000:
		v := float64(abs) / 1e6
		if v >= 10 || v == float64(int64(v)) {
			return fmt.Sprintf("%s%dM", sign, int64(v+0.5))
		}
		if v < 2 && v*10 != float64(int64(v*10)) {
			return fmt.Sprintf("%s%.2fM", sign, v)
		}
		return fmt.Sprintf("%s%.1fM", sign, v)
	case abs >= 10_000:
		return fmt.Sprintf("%s%dk", sign, (abs+500)/1000)
	case abs >= 1000:
		return fmt.Sprintf("%s%.1fk", sign, float64(abs)/1000)
	default:
		return fmt.Sprintf("%s%d", sign, abs)
	}
}

func ctxFmtPct(ratio float64) string {
	p := ratio * 100
	switch {
	case p <= 0:
		return "0%"
	case p < 0.1:
		return "<0.1%"
	case p < 1:
		return fmt.Sprintf("%.1f%%", p)
	default:
		return fmt.Sprintf("%d%%", int64(p+0.5))
	}
}

func ctxFmtBytes(b int64) string {
	switch {
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1024:
		return fmt.Sprintf("%d KB", b/1024)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// ctxBucket is one display bucket after reconciliation against the
// measured provider prompt.
type ctxBucket struct {
	ID         string
	Label      string
	EstTok     int64
	DisplayTok int64
	ShareUsed  float64
	Count      int64
	InTok      *int64
	OutTok     *int64
	Items      []server.ContextItem
}

// ctxSnap is the derived view-model for the context sheet.
type ctxSnap struct {
	Measured     int64
	Limit        int64
	Trigger      int64
	EstTotal     int64
	Unattributed int64
	UsagePct     int
	HasPct       bool
	Overflow     bool

	CacheLastIn    int64
	CacheLastRead  int64
	CacheLastWrite int64
	CachePct       int
	SessRead       int64
	SessIn         int64
	SessWrite      int64
	SessCachePct   float64
	Misses         int64
	Compacted      bool

	Buckets    []ctxBucket
	Session    []ctxBucket
	Setup      []ctxBucket
	SessionSum int64
	SetupSum   int64
	SmallSet   map[string]bool

	Suppressed bool
	Reconcile  string
	OverPct    int

	MediaCount int64
	MediaBytes int64
	MediaDims  []server.ContextMediaDim

	Steps []server.ContextStep
}

func ctxBucketLabel(b server.ContextBucket, mediaDims []server.ContextMediaDim) string {
	meta := ctxMeta(b.ID)
	switch b.ID {
	case "agents_global":
		if b.Count > 1 {
			return fmt.Sprintf("AGENTS.md (%d global)", b.Count)
		}
		return "AGENTS.md (global)"
	case "agents_local":
		if b.Count > 1 {
			return fmt.Sprintf("AGENTS.md (%d dirs)", b.Count)
		}
		return "AGENTS.md (project)"
	case "media":
		for _, d := range mediaDims {
			if strings.HasPrefix(d.Mime, "application/pdf") || strings.HasPrefix(d.Mime, "audio/") || strings.HasPrefix(d.Mime, "video/") {
				return "Media"
			}
		}
		for _, it := range b.Items {
			lower := strings.ToLower(it.Label)
			for _, ext := range []string{".pdf", ".mp3", ".wav", ".m4a", ".ogg", ".flac", ".mp4", ".webm", ".mov"} {
				if strings.HasSuffix(lower, ext) {
					return "Media"
				}
			}
		}
		return "Images"
	}
	return meta.Label
}

// snapshotFromUsage reconciles the server's estimates against the
// measured prompt, mirroring the Rune context plugin's derivation.
func snapshotFromUsage(u *server.ContextUsage, fallbackLimit int64) *ctxSnap {
	limit := u.Window.Limit
	if limit <= 0 {
		limit = fallbackLimit
	}
	last := u.Cache.Last
	measured := u.Window.Measured
	if measured <= 0 {
		measured = last.Input + last.CacheRead + last.CacheWrite
		if measured <= 0 && len(u.Steps) > 0 {
			measured = u.Steps[len(u.Steps)-1].Prompt
		}
	}

	// Fold request-time system[0] / tools[] when buckets omit them.
	byID := map[string]*server.ContextBucket{}
	var order []string
	get := func(id string) *server.ContextBucket {
		if b, ok := byID[id]; ok {
			return b
		}
		b := &server.ContextBucket{ID: id}
		byID[id] = b
		order = append(order, id)
		return b
	}
	for i := range u.Buckets {
		b := u.Buckets[i]
		if !ctxKnownCats[b.ID] {
			continue
		}
		e := get(b.ID)
		*e = b
	}
	if len(u.Prompt.System) > 0 {
		s0 := u.Prompt.System[0]
		has := false
		if b := byID["baseline"]; b != nil {
			for _, it := range b.Items {
				if it.Ref != nil && (it.Ref.Kind == "system" || it.Ref.Source == "core/system") {
					has = true
				}
			}
		}
		if s0.Tokens > 0 && !has {
			b := get("baseline")
			b.Tokens += s0.Tokens
			b.Count++
			label := s0.Label
			if label == "" {
				label = "Base & model system prompt"
			}
			b.Items = append([]server.ContextItem{{
				ID: "srv-sys-base", Label: label, Tokens: s0.Tokens, Chars: s0.Chars,
				Ref: &server.ContextRef{Kind: "system", Source: "core/system"},
			}}, b.Items...)
		}
	}
	var toolTokens, toolChars int64
	for _, tl := range u.Prompt.Tools {
		toolTokens += tl.Tokens
		toolChars += tl.Chars
	}
	if toolTokens > 0 {
		has := false
		if b := byID["cm_catalog"]; b != nil {
			for _, it := range b.Items {
				if it.Ref != nil && it.Ref.Kind == "tools" {
					has = true
				}
			}
		}
		if !has {
			b := get("cm_catalog")
			b.Tokens += toolTokens
			b.Count++
			b.Items = append(b.Items, server.ContextItem{
				ID: "srv-tool-schemas", Label: fmt.Sprintf("Native tool schemas (%d)", len(u.Prompt.Tools)),
				Tokens: toolTokens, Chars: toolChars, Ref: &server.ContextRef{Kind: "tools"},
			})
		}
	}

	var bucketSum int64
	for _, id := range order {
		bucketSum += byID[id].Tokens
	}
	estTotal := max(bucketSum, u.EstimatedTotal)

	kind := "under"
	scale := 1.0
	var unattributed, overPct int64
	switch {
	case measured <= 0:
		kind = "no_request"
	case estTotal <= measured:
		unattributed = measured - estTotal
	case float64(estTotal-measured)/float64(measured) <= 0.15:
		over := float64(estTotal-measured) / float64(measured)
		overPct = max(1, int64(over*100+0.5))
		if over <= 0.05 {
			kind = "tolerance"
		} else {
			kind = "drift"
		}
		scale = float64(measured) / float64(estTotal)
	default:
		kind = "mismatch"
		overPct = max(1, int64(float64(estTotal-measured)/float64(measured)*100+0.5))
		scale = 0
	}
	suppressed := kind == "mismatch"
	usedDenom := measured
	if usedDenom <= 0 {
		usedDenom = max(1, estTotal)
	}

	snap := &ctxSnap{
		Measured: measured, Limit: limit, EstTotal: estTotal,
		Unattributed: unattributed, Suppressed: suppressed,
		Reconcile: kind, OverPct: int(overPct),
		Compacted:   u.Compacted,
		CacheLastIn: last.Input, CacheLastRead: last.CacheRead, CacheLastWrite: last.CacheWrite,
		SessIn: u.Cache.Session.Input, SessRead: u.Cache.Session.CacheRead, SessWrite: u.Cache.Session.CacheWrite,
		Misses:     u.Cache.Misses,
		MediaCount: u.Media.Count, MediaBytes: u.Media.Bytes, MediaDims: u.Media.Dims,
		Steps:    u.Steps,
		SmallSet: map[string]bool{},
		Trigger:  u.Window.CompactionTrigger,
	}
	if snap.Trigger <= 0 && limit > 0 {
		reserve := u.Window.Reserve
		if reserve <= 0 {
			reserve = max(16000, limit*15/100)
		}
		snap.Trigger = max(1, limit-reserve)
	}
	for _, id := range order {
		b := byID[id]
		if b.Tokens <= 0 {
			continue
		}
		disp := b.Tokens
		if kind != "mismatch" && measured > 0 {
			disp = int64(float64(b.Tokens)*scale + 0.5)
		}
		if kind == "mismatch" {
			disp = 0
		}
		shareBase := float64(b.Tokens)
		if measured > 0 && !suppressed {
			shareBase = float64(disp)
		}
		cb := ctxBucket{
			ID: b.ID, Label: ctxBucketLabel(*b, u.Media.Dims),
			EstTok: b.Tokens, DisplayTok: disp,
			ShareUsed: shareBase / float64(usedDenom),
			Count:     b.Count, InTok: b.InTok, OutTok: b.OutTok, Items: b.Items,
		}
		snap.Buckets = append(snap.Buckets, cb)
		if measured > 0 && disp > 0 && float64(disp)/float64(max(1, measured)) < 0.018 {
			snap.SmallSet[b.ID] = true
		}
		tok := cb.EstTok
		if !suppressed && measured > 0 {
			tok = disp
		}
		if ctxSessionCats[b.ID] {
			snap.Session = append(snap.Session, cb)
			snap.SessionSum += tok
		}
		if ctxSetupCats[b.ID] {
			snap.Setup = append(snap.Setup, cb)
			snap.SetupSum += tok
		}
	}
	// Buckets arrive sorted by estimate descending (server order is
	// not guaranteed); keep session/setup slices in the same order.
	sortCtxBuckets(snap.Buckets)
	sortCtxBuckets(snap.Session)
	sortCtxBuckets(snap.Setup)

	if limit > 0 && measured > 0 {
		snap.HasPct = true
		snap.UsagePct = int((measured*100 + limit/2) / limit)
		snap.Overflow = measured > limit
	}
	lastDenom := snap.CacheLastIn + snap.CacheLastRead + snap.CacheLastWrite
	if lastDenom > 0 {
		snap.CachePct = int((snap.CacheLastRead*100 + lastDenom/2) / lastDenom)
	} else if measured > 0 {
		snap.CachePct = int((snap.CacheLastRead*100 + measured/2) / measured)
	}
	sessDenom := snap.SessIn + snap.SessRead + snap.SessWrite
	if sessDenom > 0 {
		snap.SessCachePct = 100 * float64(snap.SessRead) / float64(sessDenom)
	}
	return snap
}

func sortCtxBuckets(bs []ctxBucket) {
	// Insertion sort by estimate descending; bucket counts are small.
	for i := 1; i < len(bs); i++ {
		for j := i; j > 0 && bs[j].EstTok > bs[j-1].EstTok; j-- {
			bs[j], bs[j-1] = bs[j-1], bs[j]
		}
	}
}

// ctxState is the context sheet + raw modal state.
type ctxState struct {
	usage    *server.ContextUsage
	snap     *ctxSnap
	sid      string
	fetching bool
	err      string

	mode    string
	selCat  string
	showAll map[string]bool
	ledger  map[string]ctxLedgerLink

	raw         *server.ContextRaw
	rawSid      string
	rawFetch    bool
	rawErr      string
	rawFilter   string
	rawSel      int
	rawTarget   *server.ContextItem
	rawBucket   string
	partLoading bool
	partErr     string
	part        *ctxPartDetail
	partPos     int
	partCache   map[int]*ctxPartDetail
	toolTab     string
}

type ctxLedgerLink struct {
	Item   *server.ContextItem
	Bucket string
}

// ctxPartDetail is one loaded raw part's readable content.
type ctxPartDetail struct {
	Text    string
	Meta    string
	Chars   int64
	Tool    bool
	InText  string
	OutText string
	ErrText string
	InTok   int64
	OutTok  int64
	ErrTok  int64
	Media   []entryAttachment
}

// openContextSheet opens the Rune-style context breakdown. It is
// separate from the cache sheet: the gauge button and /context land
// here, the cache button and /usage land on the cache sheet.
func (a *App) openContextSheet() {
	a.mu.Lock()
	a.contextOpen = true
	a.cacheOpen = false
	a.rawOpen = false
	a.mu.Unlock()
	a.refreshContext()
	a.render()
}

// closeContextSheet dismisses the context sheet and any raw modal over it.
func (a *App) closeContextSheet() {
	a.mu.Lock()
	if !a.contextOpen && !a.rawOpen {
		a.mu.Unlock()
		return
	}
	a.contextOpen = false
	a.rawOpen = false
	a.mu.Unlock()
	a.render()
}

// closeSheets dismisses the context, cache, and raw sheets.
func (a *App) closeSheets() {
	a.mu.Lock()
	a.contextOpen = false
	a.cacheOpen = false
	a.rawOpen = false
	a.mu.Unlock()
	a.render()
}

func (a *App) refreshContext() {
	sid := a.getSession()
	svc := a.svc
	a.mu.Lock()
	if a.ctx.fetching {
		a.mu.Unlock()
		return
	}
	if sid == "" || svc == nil || !a.svcMode {
		a.ctx.err = ctxNoServiceMsg
		a.mu.Unlock()
		a.render()
		return
	}
	a.ctx.fetching = true
	a.ctx.sid = sid
	fallback := int64(a.model.ContextSize)
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		u, err := svc.ContextUsage(ctx, sid, false)
		a.mu.Lock()
		a.ctx.fetching = false
		if err != nil {
			a.ctx.err = ctxUpgradeMsg
		} else {
			a.ctx.usage = u
			a.ctx.snap = snapshotFromUsage(u, fallback)
			a.ctx.err = ""
			a.ctx.sid = sid
		}
		open := a.contextOpen
		a.mu.Unlock()
		if open {
			a.render()
		}
	}()
}

// ctxActiveCat reports whether id is the pinned category (or in the
// pinned small-bucket group). Tern delivers no hover events, so the
// highlight/dim treatment keys off this selection: clicking a tile
// or ledger row pins it and dims the rest across map, chart, rail,
// and ledger, exactly as Rune's click-to-filter does.
func (a *App) ctxActiveCat(snap *ctxSnap, id string) bool {
	sel := a.ctx.selCat
	if sel == "" {
		return false
	}
	if id == ctxSmallKey {
		return sel == ctxSmallKey || snap.SmallSet[sel]
	}
	if sel == ctxSmallKey {
		return snap.SmallSet[id]
	}
	return sel == id
}

func (a *App) ctxDimmed(snap *ctxSnap, id string) bool {
	return a.ctx.selCat != "" && !a.ctxActiveCat(snap, id)
}

func (a *App) contextSelect(rowID string) {
	a.mu.Lock()
	switch {
	case strings.HasPrefix(rowID, "bucket:"):
		cat := strings.TrimPrefix(rowID, "bucket:")
		if a.ctx.selCat == cat {
			a.ctx.selCat = ""
		} else {
			a.ctx.selCat = cat
		}
		a.mu.Unlock()
		a.render()
	case rowID == "unattr":
		if a.ctx.selCat == "unattributed" {
			a.ctx.selCat = ""
		} else {
			a.ctx.selCat = "unattributed"
		}
		a.mu.Unlock()
		a.render()
	case strings.HasPrefix(rowID, "more:"):
		cat := strings.TrimPrefix(rowID, "more:")
		if a.ctx.showAll == nil {
			a.ctx.showAll = map[string]bool{}
		}
		a.ctx.showAll[cat] = true
		a.mu.Unlock()
		a.render()
	case strings.HasPrefix(rowID, "rawall:"):
		a.mu.Unlock()
		a.openContextRaw(nil)
	case strings.HasPrefix(rowID, "item:"):
		link := a.ctx.ledger[rowID]
		a.mu.Unlock()
		a.openContextRaw(link.Item)
	default:
		a.mu.Unlock()
	}
}

func (a *App) exportContextJSON() {
	sid := a.getSession()
	if sid == "" {
		return
	}
	name := a.model.Title
	if name == "" {
		name = sid
	}
	slug := strings.ToLower(name)
	slug = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, slug)
	slug = strings.Trim(slug, "-")
	if len(slug) > 250 {
		slug = slug[:250]
	}
	if slug == "" {
		slug = sid
	}
	a.exportJSON(filepath.Join(a.cwd, slug+".json"))
}

// contextNodeLocked builds the floating context sheet. Caller holds mu.
func (a *App) contextNodeLocked() tern.Element {
	if !a.contextOpen {
		return nil
	}
	snap := a.ctx.snap
	children := []tern.Element{}
	switch {
	case snap == nil && a.ctx.err != "":
		children = append(children, ctxStatusCard("ctx-error", "Could not load breakdown", a.ctx.err, true, a))
	case snap == nil || (snap.Measured == 0 && len(snap.Buckets) == 0):
		if a.ctx.fetching {
			children = append(children, ctxStatusCard("ctx-loading", "Reading active context…", "", false, a))
		} else {
			children = append(children, ctxStatusCard("ctx-empty", "No context yet", "Send a message to see what fills the window.", false, a))
		}
	default:
		children = append(children, a.ctxHeaderLocked(snap))
		if snap.Reconcile == "drift" {
			children = append(children, ui.Text{
				Common: ui.Common{Key: "ctx-drift", Tone: ui.ToneMuted},
				Text:   fmt.Sprintf("Breakdown scaled down %d%% to match provider prompt total (cross-model tokenizer drift).", snap.OverPct),
			})
		}
		if snap.Suppressed {
			children = append(children, ui.Text{
				Common: ui.Common{Key: "ctx-mismatch", Tone: ui.ToneWarning},
				Text:   fmt.Sprintf("Estimates exceed model total by %d%%. Showing unscaled counts.", snap.OverPct),
			})
		} else if snap.Measured > 0 {
			children = append(children, a.ctxMapLocked(snap))
		}
		if len(snap.Steps) > 0 {
			children = append(children, a.ctxTemporalLocked(snap))
		}
		if len(snap.Session) > 0 {
			children = append(children, a.ctxLedgerSectionLocked(snap, "Session", snap.Session, snap.SessionSum, len(snap.Setup) == 0))
		}
		if len(snap.Setup) > 0 {
			children = append(children, a.ctxLedgerSectionLocked(snap, "Setup & rules", snap.Setup, snap.SetupSum, true))
		}
	}

	meta := a.model.Model
	return ui.Overlay{
		Common: ui.Common{
			Key:     "context",
			Role:    roleApp + ".context",
			Actions: &ui.Actions{Outside: "close"},
			OnAction: map[string]func(*tern.Action){
				"close": func(*tern.Action) { a.closeContextSheet() },
			},
		},
		Anchor: ui.AnchorCenter,
		Size:   ui.SizeLG,
		Modal:  true,
		Head:   ui.T("Context"),
		Icon:   ui.IconGauge,
		Meta:   ui.T(meta),
		End: ui.Button{
			Common: ui.Common{
				Key:   "context-close",
				Title: "Close",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { a.closeContextSheet() },
				},
			},
			Icon:    ui.IconX,
			Variant: ui.ButtonQuiet,
		},
		Children: ui.Nodes(ui.Scroll{
			Common:   ui.Common{Key: "context-scroll", Grow: 1},
			Children: ui.Nodes(ui.Col{Common: ui.Common{Key: "context-body"}, Gap: ui.GapMD, Children: ui.Nodes(children...)}),
		}),
	}
}

func ctxStatusCard(key, title, sub string, retry bool, a *App) tern.Element {
	kids := []tern.Element{ui.Text{Common: ui.Common{Key: key + "-title"}, Text: title}}
	if sub != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: key + "-sub", Tone: ui.ToneMuted}, Text: sub})
	}
	if retry {
		kids = append(kids, ui.Button{
			Common: ui.Common{Key: key + "-retry", OnClick: func(*tern.Action) { a.refreshContext() }},
			Text:   "Retry",
		})
	}
	return ui.Card{
		Common:   ui.Common{Key: key},
		Children: ui.Nodes(ui.Col{Common: ui.Common{Key: key + "-col"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: ui.Nodes(kids...)}),
	}
}

// ctxHeaderLocked builds the sheet header: ring, used share, cache
// hit toggle, Raw and export buttons, and the segmented rail with
// the auto-compact tick. Caller holds mu.
func (a *App) ctxHeaderLocked(snap *ctxSnap) tern.Element {
	hero := fmt.Sprintf("%d%%", snap.UsagePct)
	if !snap.HasPct {
		hero = ctxFmtTok(snap.Measured)
	}
	spans := []ui.Span{{T: hero, S: "strong"}}
	if snap.Limit > 0 {
		spans = append(spans, ui.Span{T: fmt.Sprintf(" · %s / %s", ctxFmtTok(snap.Measured), ctxFmtTok(snap.Limit)), S: "muted"})
	}
	if snap.Overflow {
		spans = append(spans, ui.Span{T: " · Over limit", S: "error strong"})
	}
	left := []tern.Element{ui.Text{Common: ui.Common{Key: "ctx-hero"}, Spans: spans}}
	if snap.Measured > 0 {
		left = append(left, ui.Button{
			Common: ui.Common{
				Key:   "ctx-cache-btn",
				Title: fmt.Sprintf("Share of input tokens served from cache (%s)", ctxCacheScope(snap)),
				OnClick: func(*tern.Action) {
					a.mu.Lock()
					if a.ctx.mode == "cache" {
						a.ctx.mode = "added"
					} else {
						a.ctx.mode = "cache"
					}
					a.mu.Unlock()
					a.render()
				},
			},
			Text:    fmt.Sprintf("Cache hit %.2f%%", snap.SessCachePct),
			On:      a.ctx.mode == "cache",
			Variant: ui.ButtonQuiet,
			Size:    ui.SizeSM,
		})
	}
	frac := 0.0
	if snap.Limit > 0 {
		frac = float64(snap.Measured) / float64(snap.Limit)
		if frac > 1 {
			frac = 1
		}
	}
	warn, bad := 0.75, 0.9
	headRow := ui.Row{
		Common: ui.Common{Key: "ctx-head"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapMD,
		Children: ui.Nodes(
			ui.Meter{
				Common:     ui.Common{Key: "ctx-ring", Title: "Context used"},
				Style:      ui.MeterRing,
				Size:       ui.SizeSM,
				Value:      &frac,
				Thresholds: &ui.Thresholds{Warn: &warn, Bad: &bad},
			},
			ui.Row{Common: ui.Common{Key: "ctx-head-left", Grow: 1}, Align: ui.AlignCenter, Gap: ui.GapSM, Children: ui.Nodes(left...)},
			ui.Button{
				Common: ui.Common{
					Key:     "ctx-raw-btn",
					Title:   "Raw context",
					OnClick: func(*tern.Action) { a.openContextRaw(nil) },
				},
				Text:    "Raw",
				On:      a.rawOpen,
				Variant: ui.ButtonQuiet,
				Size:    ui.SizeSM,
			},
			ui.Button{
				Common: ui.Common{
					Key:     "ctx-export-btn",
					Title:   "Export session JSON",
					OnClick: func(*tern.Action) { a.exportContextJSON() },
				},
				Icon:    ui.IconDownload,
				Variant: ui.ButtonQuiet,
				Size:    ui.SizeSM,
			},
		),
	}

	railDenom := snap.Limit
	if snap.Measured > railDenom {
		railDenom = snap.Measured
	}
	if railDenom <= 0 {
		railDenom = max(1, snap.EstTotal)
	}
	var parts []ui.Part
	for _, b := range snap.Buckets {
		share := float64(b.DisplayTok) / float64(railDenom)
		if snap.Suppressed {
			share = float64(b.EstTok) / float64(railDenom)
		}
		if share < 0.0025 {
			continue
		}
		token := ctxMeta(b.ID).Token
		if a.ctxDimmed(snap, b.ID) {
			token = "muted"
		}
		parts = append(parts, ui.Part{Value: share, Token: token, Label: fmt.Sprintf("%s %s", b.Label, ctxFmtTok(b.DisplayTok))})
	}
	if snap.Unattributed > 0 && float64(snap.Unattributed)/float64(railDenom) >= 0.0025 {
		parts = append(parts, ui.Part{Value: float64(snap.Unattributed) / float64(railDenom), Token: "muted", Label: "Unattributed " + ctxFmtTok(snap.Unattributed)})
	}
	rail := ui.Meter{
		Common: ui.Common{Key: "ctx-rail", Title: ctxRailTitle(snap)},
		Parts:  parts,
		Label:  ui.T(ctxFmtTok(snap.Measured)),
		Total:  ui.T("/ " + ctxFmtTok(snap.Limit)),
	}
	if snap.Trigger > 0 && snap.Trigger < railDenom {
		at := float64(snap.Trigger) / float64(railDenom)
		rail.Marks = []ui.MeterMark{{At: at, Title: fmt.Sprintf("Auto-compact trigger (%s)", ctxFmtTok(snap.Trigger))}}
	}
	return ui.Col{
		Common:   ui.Common{Key: "ctx-header"},
		Gap:      ui.GapSM,
		Children: ui.Nodes(headRow, rail),
	}
}

func ctxRailTitle(snap *ctxSnap) string {
	if snap.Trigger > 0 {
		return fmt.Sprintf("Auto-compact trigger (%s)", ctxFmtTok(snap.Trigger))
	}
	return "Context used"
}

func ctxCacheScope(snap *ctxSnap) string {
	scope := "full session"
	if snap.Compacted {
		scope = "since compaction"
	}
	steps := len(snap.Steps)
	return fmt.Sprintf("%s · %d %s", scope, steps, map[bool]string{true: "request", false: "requests"}[steps == 1])
}

// ctxMapLocked builds the proportional tile map: buckets at or above
// 1.8% of measured get a tile, the rest fold into one small tile.
func (a *App) ctxMapLocked(snap *ctxSnap) tern.Element {
	type tile struct {
		id    string
		label string
		value int64
		share float64
		meta  ctxCatMeta
	}
	var tiles []tile
	var smallSum int64
	smallAllSetup := true
	for _, b := range snap.Buckets {
		if b.DisplayTok <= 0 {
			continue
		}
		if float64(b.DisplayTok)/float64(max(1, snap.Measured)) < 0.018 {
			smallSum += b.DisplayTok
			if !ctxSetupCats[b.ID] {
				smallAllSetup = false
			}
			continue
		}
		tiles = append(tiles, tile{id: b.ID, label: b.Label, value: b.DisplayTok, share: b.ShareUsed, meta: ctxMeta(b.ID)})
	}
	if smallSum > 0 && float64(smallSum)/float64(max(1, snap.Measured)) >= 0.008 {
		label := "Other"
		if smallAllSetup {
			label = "Setup"
		}
		tiles = append(tiles, tile{id: ctxSmallKey, label: label, value: smallSum, share: float64(smallSum) / float64(max(1, snap.Measured)), meta: ctxMeta("baseline")})
	}
	if snap.Unattributed > 0 && float64(snap.Unattributed)/float64(max(1, snap.Measured)) >= 0.015 {
		tiles = append(tiles, tile{id: "unattributed", label: "Unattributed", value: snap.Unattributed, share: float64(snap.Unattributed) / float64(max(1, snap.Measured)), meta: ctxMeta("unattributed")})
	}

	kids := []tern.Element{}
	for _, t := range tiles {
		t := t
		selected := a.ctxActiveCat(snap, t.id)
		dimmed := a.ctxDimmed(snap, t.id)
		tone := t.meta.Tone
		head := ui.T(t.label)
		if dimmed {
			tone = ui.ToneMuted
			head = ui.Spans(ui.Span{T: t.label, S: "muted"})
		}
		pctStyle := "strong"
		if dimmed {
			pctStyle = "muted"
		}
		body := []tern.Element{ui.Text{
			Common: ui.Common{Key: "tile-val-" + t.id},
			Spans: []ui.Span{
				{T: ctxFmtPct(t.share), S: pctStyle},
				{T: " " + ctxFmtTok(t.value), S: "dim mono"},
			},
		}}
		kids = append(kids, ui.Card{
			Common: ui.Common{
				Key:   "ctx-tile-" + t.id,
				Grow:  1,
				Basis: ui.BasisFrac(t.share),
				Min:   &ui.Bounds{W: ui.Ch(16), H: ui.Lines(5)},
				Tone:  tone,
				Title: fmt.Sprintf("%s · %s (%s)", t.label, ctxFmtTok(t.value), ctxFmtPct(t.share)),
				OnClick: func(*tern.Action) {
					a.mu.Lock()
					if a.ctx.selCat == t.id {
						a.ctx.selCat = ""
					} else {
						a.ctx.selCat = t.id
					}
					a.mu.Unlock()
					a.render()
				},
			},
			Head:     head,
			Icon:     t.meta.Icon,
			Selected: selected,
			Children: ui.Nodes(body...),
		})
	}
	return ui.Col{
		Common:   ui.Common{Key: "ctx-map"},
		Gap:      ui.GapSM,
		Children: ui.Nodes(ui.Text{Common: ui.Common{Key: "ctx-map-title", Tone: ui.ToneMuted}, Text: "Context used"}, ui.Row{Common: ui.Common{Key: "ctx-map-row"}, Gap: ui.GapSM, Align: ui.AlignStretch, Wrap: true, Children: ui.Nodes(kids...)}),
	}
}

// ctxTemporalLocked builds the Added/Total/Cache chart section.
func (a *App) ctxTemporalLocked(snap *ctxSnap) tern.Element {
	mode := a.ctx.mode
	if mode == "" {
		mode = "added"
	}
	title := "Added over time"
	if mode == "total" {
		title = "Cumulative growth"
	} else if mode == "cache" {
		title = "Cache hit rate"
	}
	modeBtn := func(id, label string) tern.Element {
		return ui.Button{
			Common: ui.Common{
				Key:   "ctx-mode-" + id,
				Title: label,
				OnClick: func(*tern.Action) {
					a.mu.Lock()
					a.ctx.mode = id
					a.mu.Unlock()
					a.render()
				},
			},
			Text:    label,
			On:      mode == id,
			Variant: ui.ButtonQuiet,
			Size:    ui.SizeSM,
		}
	}
	head := ui.Row{
		Common: ui.Common{Key: "ctx-time-head"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Text{Common: ui.Common{Key: "ctx-time-title", Tone: ui.ToneMuted, Grow: 1}, Text: title},
			modeBtn("added", "Added"),
			modeBtn("total", "Total"),
			modeBtn("cache", "Cache"),
		),
	}

	steps := snap.Steps
	cols := 48
	if len(steps) < cols {
		cols = len(steps)
	}
	if cols < 1 {
		cols = 1
	}
	binRange := func(b int) (int, int) {
		s0 := b * len(steps) / cols
		s1 := (b + 1) * len(steps) / cols
		if s1 <= s0 {
			s1 = s0 + 1
		}
		if s1 > len(steps) {
			s1 = len(steps)
		}
		return s0, s1
	}

	chart := ui.Chart{Common: ui.Common{Key: "ctx-time-chart"}, Size: ui.SizeMD}
	var left, mid, right string
	switch mode {
	case "total":
		chart.Kind = ui.ChartLine
		var pts []ui.Point
		for b := 0; b < cols; b++ {
			_, s1 := binRange(b)
			v := float64(steps[s1-1].Prompt)
			pts = append(pts, ui.Point{Value: v, Title: fmt.Sprintf("#%d · %s", binStepIndex(steps, s1-1), ctxFmtTok(int64(v)))})
		}
		chart.Lines = []ui.ChartSeries{{Label: "Prompt", Values: pts}}
		lim := float64(max(1, snap.Limit))
		chart.Max = &lim
		if snap.Trigger > 0 {
			chart.Marks = []ui.ChartMark{{Value: float64(snap.Trigger), Title: fmt.Sprintf("compact %s", ctxFmtTok(snap.Trigger))}}
			mid = "compact " + ctxFmtTok(snap.Trigger)
		}
	case "cache":
		chart.Kind = ui.ChartBars
		for b := 0; b < cols; b++ {
			s0, s1 := binRange(b)
			var sumRead, sumPrompt int64
			miss := false
			for i := s0; i < s1; i++ {
				sumRead += steps[i].CacheRead
				sumPrompt += steps[i].Prompt
				if i > 0 && steps[i].Prompt > 0 && steps[i].CacheRead*2 < steps[i].Prompt {
					miss = true
				}
			}
			pct := 0.0
			if sumPrompt > 0 {
				pct = float64(sumRead) / float64(sumPrompt)
			}
			tone := ui.ToneMuted
			if pct <= 0.01 {
				tone = ui.ToneWarning
			} else if miss && pct < 0.65 {
				tone = ui.ToneWarning
			} else if pct >= 0.9 {
				tone = ui.ToneSuccess
			}
			chart.Series = append(chart.Series, ui.Point{Value: pct * 100, Tone: tone, Title: fmt.Sprintf("%d%% cache hit", int(pct*100+0.5))})
		}
		hundred := 100.0
		zero := 0.0
		chart.Min = &zero
		chart.Max = &hundred
		left = "0–100%"
		mid = fmt.Sprintf("%.2f%%", snap.SessCachePct)
		if snap.Misses > 0 {
			mid += fmt.Sprintf(" · %d misses", snap.Misses)
		}
		right = fmt.Sprintf("last %d%%", snap.CachePct)
	default: // added
		chart.Kind = ui.ChartBars
		chart.Common.Role = "topencode.context.added"
		type bin struct {
			tot int64
			cat string
		}
		bins := make([]bin, cols)
		peak := int64(0)
		for b := 0; b < cols; b++ {
			s0, s1 := binRange(b)
			catSum := map[string]int64{}
			var tot int64
			for i := s0; i < s1; i++ {
				st := steps[i]
				isFirst := i == 0
				add := max(0, st.Delta)
				if isFirst {
					add = max(0, st.Prompt)
				}
				tot += add
				cat := st.Primary
				if isFirst {
					cat = "baseline"
				}
				if cat == "" {
					cat = "codemode"
				}
				catSum[cat] += max(1, add)
			}
			best, bestV := "codemode", int64(-1)
			for c, v := range catSum {
				if v > bestV {
					best, bestV = c, v
				}
			}
			bins[b] = bin{tot: tot, cat: best}
			if b > 0 && tot > peak {
				peak = tot
			}
		}
		if peak <= 0 && cols > 0 {
			peak = max(1, bins[0].tot)
		}
		for _, bn := range bins {
			tone := ctxMeta(bn.cat).Tone
			if a.ctxDimmed(snap, bn.cat) {
				tone = ui.ToneMuted
			}
			chart.Series = append(chart.Series, ui.Point{
				Value: float64(bn.tot),
				Tone:  tone,
				Title: fmt.Sprintf("%s · %s", ctxMeta(bn.cat).Label, ctxFmtTok(bn.tot)),
			})
		}
		if peak > 0 {
			peakF := float64(peak)
			chart.Max = &peakF
		}
		left = fmt.Sprintf("#%d · %s", binStepIndex(steps, 0), ctxFmtTok(steps[0].Prompt))
		if len(steps) > 1 {
			mid = "peak +" + ctxFmtTok(peak)
		}
		right = fmt.Sprintf("#%d · %s", binStepIndex(steps, len(steps)-1), ctxFmtTok(steps[len(steps)-1].Prompt))
	}
	if mode != "cache" {
		if left == "" && len(steps) > 0 {
			left = fmt.Sprintf("#%d · %s", binStepIndex(steps, 0), ctxFmtTok(steps[0].Prompt))
		}
		if right == "" && len(steps) > 0 {
			right = fmt.Sprintf("#%d · %s", binStepIndex(steps, len(steps)-1), ctxFmtTok(steps[len(steps)-1].Prompt))
		}
	}
	chart.Common.Max = &ui.Bounds{H: ui.Lines(3)}
	footer := ui.Row{
		Common: ui.Common{Key: "ctx-time-foot"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Text{Common: ui.Common{Key: "ctx-time-left"}, Spans: []ui.Span{{T: left, S: "dim mono"}}},
			ui.Text{Common: ui.Common{Key: "ctx-time-mid", Grow: 1}, Spans: []ui.Span{{T: mid, S: "dim mono"}}},
			ui.Text{Common: ui.Common{Key: "ctx-time-right"}, Spans: []ui.Span{{T: right, S: "dim mono"}}},
		),
	}
	return ui.Col{
		Common:   ui.Common{Key: "ctx-time"},
		Gap:      ui.GapSM,
		Children: ui.Nodes(head, ui.Card{Common: ui.Common{Key: "ctx-time-card"}, Children: ui.Nodes(chart, footer)}),
	}
}

func binStepIndex(steps []server.ContextStep, i int) int {
	if steps[i].Seq > 0 {
		return int(steps[i].Seq)
	}
	return i + 1
}

// ctxLedgerSectionLocked builds one ledger section (Session or
// Setup & rules): each bucket is a native collapsible bare card, so
// fold/unfold animates in Tern instead of snapping table rows in.
func (a *App) ctxLedgerSectionLocked(snap *ctxSnap, title string, buckets []ctxBucket, sum int64, includeFooter bool) tern.Element {
	if a.ctx.ledger == nil {
		a.ctx.ledger = map[string]ctxLedgerLink{}
	}
	denom := max(1, snap.Measured)
	if snap.Suppressed {
		denom = max(1, snap.EstTotal)
	}
	var parts []tern.Element
	addSep := func() {
		if len(parts) > 0 {
			parts = append(parts, ui.Rule{Common: ui.Common{Key: fmt.Sprintf("ctx-ledger-rule-%s-%d", title, len(parts))}})
		}
	}
	for _, b := range buckets {
		addSep()
		parts = append(parts, a.ctxBucketCardLocked(snap, b, denom))
	}
	if includeFooter && snap.Reconcile == "under" && snap.Unattributed >= max(400, denom*15/1000) {
		addSep()
		parts = append(parts, a.ctxUnattributedCardLocked(snap, denom))
	}
	if includeFooter && snap.MediaCount > 0 && !snapHasBucket(snap, "media") {
		addSep()
		parts = append(parts, a.ctxMediaInfoRowLocked(snap))
	}

	head := ui.Row{
		Common: ui.Common{Key: "ctx-ledger-head-" + title},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Text{Common: ui.Common{Key: "ctx-ledger-title", Tone: ui.ToneMuted, Grow: 1}, Text: title},
			ui.Text{Common: ui.Common{Key: "ctx-ledger-sum"}, Spans: []ui.Span{{T: ctxFmtTok(sum), S: "dim mono"}}},
		),
	}
	return ui.Col{
		Common:   ui.Common{Key: "ctx-ledger-sec-" + title},
		Gap:      ui.GapSM,
		Children: ui.Nodes(head, ui.Col{Common: ui.Common{Key: "ctx-ledger-" + title}, Children: ui.Nodes(parts...)}),
	}
}

func (a *App) ctxBucketCardLocked(snap *ctxSnap, b ctxBucket, denom int64) tern.Element {
	meta := ctxMeta(b.ID)
	tok := b.DisplayTok
	if snap.Suppressed || snap.Measured <= 0 {
		tok = b.EstTok
	}
	share := ctxFmtPct(b.ShareUsed)
	if snap.Suppressed {
		share = "—"
	}
	barVal := float64(tok) / float64(denom)
	if barVal > 1 {
		barVal = 1
	}
	open := a.ctx.selCat == b.ID
	dimmed := a.ctxDimmed(snap, b.ID)
	cellTone := meta.Tone
	labelStyle := ""
	if dimmed {
		cellTone = ui.ToneMuted
		labelStyle = "muted"
	} else if open {
		labelStyle = "strong"
	}
	foldable := len(b.Items) > 0
	hint := "click to filter"
	if foldable {
		hint = "click to fold/unfold items"
	}
	headRow := a.ctxHeadRowLocked("bucket-"+b.ID, meta.Icon, cellTone, b.Label, labelStyle, barVal, tok, share, dimmed)
	card := ui.Card{
		Common: ui.Common{
			Key:   "bucket-" + b.ID,
			Role:  "topencode.context.bucket",
			Tone:  cellTone,
			Title: fmt.Sprintf("%s · %s (%s) — %s", b.Label, ctxFmtTok(tok), share, hint),
		},
		Variant:     ui.CardBare,
		Collapsible: foldable,
		Collapsed:   !open,
		Selected:    open,
		HeadNode:    headRow,
	}
	if foldable {
		cat := b.ID
		card.Common.OnToggle = func(ev *tern.Toggle) {
			a.mu.Lock()
			if ev.Collapsed {
				if a.ctx.selCat == cat {
					a.ctx.selCat = ""
				}
			} else {
				a.ctx.selCat = cat
			}
			a.mu.Unlock()
			a.render()
		}
		card.Children = ui.Nodes(a.ctxDrilldownLocked(b)...)
	} else {
		cat := b.ID
		card.Common.OnClick = func(*tern.Action) {
			a.mu.Lock()
			if a.ctx.selCat == cat {
				a.ctx.selCat = ""
			} else {
				a.ctx.selCat = cat
			}
			a.mu.Unlock()
			a.render()
		}
	}
	return card
}

func (a *App) ctxUnattributedCardLocked(snap *ctxSnap, denom int64) tern.Element {
	uShare := float64(snap.Unattributed) / float64(denom)
	uVal := uShare
	open := a.ctx.selCat == "unattributed"
	dimmed := a.ctxDimmed(snap, "unattributed")
	labelStyle := ""
	if open {
		labelStyle = "strong"
	} else if dimmed {
		labelStyle = "muted"
	}
	headRow := a.ctxHeadRowLocked("bucket-unattributed", ui.IconMore, ui.ToneMuted, "Unattributed", labelStyle, uVal, snap.Unattributed, ctxFmtPct(uShare), dimmed)
	return ui.Card{
		Common: ui.Common{
			Key:   "bucket-unattributed",
			Role:  "topencode.context.bucket",
			Tone:  ui.ToneMuted,
			Title: fmt.Sprintf("Unattributed · %s (%s) — click to fold/unfold note", ctxFmtTok(snap.Unattributed), ctxFmtPct(uShare)),
			OnToggle: func(ev *tern.Toggle) {
				a.mu.Lock()
				if ev.Collapsed {
					if a.ctx.selCat == "unattributed" {
						a.ctx.selCat = ""
					}
				} else {
					a.ctx.selCat = "unattributed"
				}
				a.mu.Unlock()
				a.render()
			},
		},
		Variant:     ui.CardBare,
		Collapsible: true,
		Collapsed:   !open,
		Selected:    open,
		HeadNode:    headRow,
		Children: ui.Nodes(ui.Text{
			Common: ui.Common{Key: "unattr-note", Tone: ui.ToneMuted},
			Spans: []ui.Span{
				{T: "↳ ", S: "muted"},
				{T: "Includes tokenizer variance, unpersisted request-time additions (tool schemas or ephemeral plugin context hooks), and any unmeasured media.", S: "muted"},
			},
		}),
	}
}

func (a *App) ctxMediaInfoRowLocked(snap *ctxSnap) tern.Element {
	meta := fmt.Sprintf("%d images", snap.MediaCount)
	tokText := ctxFmtBytes(snap.MediaBytes)
	if len(snap.MediaDims) > 0 {
		tokText += fmt.Sprintf(" (%dx%d)", snap.MediaDims[0].Width, snap.MediaDims[0].Height)
	}
	mediaTone := ctxMeta("media").Tone
	style := ""
	if a.ctxDimmed(snap, "media") {
		mediaTone = ui.ToneMuted
		style = "muted"
	}
	return ui.Row{
		Common: ui.Common{Key: "media-info", Role: "topencode.context.bucket", Tone: mediaTone},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Icon{Common: ui.Common{Key: "media-info-icon", Tone: mediaTone}, Name: ui.IconImage},
			ui.Text{Common: ui.Common{Key: "media-info-name", Grow: 1}, Spans: []ui.Span{{T: meta, S: style}}, Truncate: ui.TruncateEnd},
			ui.Text{Common: ui.Common{Key: "media-info-tokens"}, Spans: []ui.Span{{T: tokText, S: "dim mono"}}},
		),
	}
}

// ctxHeadRowLocked is one ledger bucket's head row: category icon,
// label, meter bar, token count, and share.
func (a *App) ctxHeadRowLocked(key string, icon ui.IconName, tone ui.Tone, label, labelStyle string, barVal float64, tok int64, share string, dimmed bool) tern.Element {
	tokStyle := "mono"
	shareStyle := "dim mono"
	if dimmed {
		tokStyle = "dim mono"
	}
	return ui.Row{
		Common: ui.Common{Key: key + "-head"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Icon{Common: ui.Common{Key: key + "-icon", Tone: tone}, Name: icon},
			ui.Text{Common: ui.Common{Key: key + "-label", Grow: 1}, Spans: []ui.Span{{T: label, S: labelStyle}}, Truncate: ui.TruncateEnd},
			ui.Meter{
				Common: ui.Common{
					Key:   key + "-bar",
					Tone:  tone,
					Grow:  1,
					Min:   &ui.Bounds{W: ui.Ch(6)},
					Max:   &ui.Bounds{W: ui.Ch(18)},
					Title: fmt.Sprintf("%s · %s (%s)", label, ctxFmtTok(tok), share),
				},
				Value: &barVal,
			},
			ui.Text{Common: ui.Common{Key: key + "-tokens"}, Spans: []ui.Span{{T: ctxFmtTok(tok), S: tokStyle}}},
			ui.Text{Common: ui.Common{Key: key + "-share"}, Spans: []ui.Span{{T: share, S: shareStyle}}},
		),
	}
}

func snapHasBucket(snap *ctxSnap, id string) bool {
	for _, b := range snap.Buckets {
		if b.ID == id {
			return true
		}
	}
	return false
}

// ctxDrilldownLocked builds a bucket's item rows for its card body.
func (a *App) ctxDrilldownLocked(b ctxBucket) []tern.Element {
	var rows []tern.Element
	items := b.Items
	showAll := a.ctx.showAll[b.ID]
	visible := items
	if !showAll && len(items) > 8 {
		visible = items[:8]
	}
	for i := range visible {
		it := visible[i]
		rowID := fmt.Sprintf("item:%s:%d", b.ID, i)
		a.ctx.ledger[rowID] = ctxLedgerLink{Item: &visible[i], Bucket: b.ID}
		title := fmt.Sprintf("%s · %s tok", it.Label, ctxFmtTok(it.Tokens))
		if it.Ref != nil {
			title += " — open in Raw"
		}
		rows = append(rows, ui.Row{
			Common: ui.Common{
				Key:   fmt.Sprintf("item-%s-%d", b.ID, i),
				Role:  "topencode.context.item",
				Title: title,
				OnClick: func(*tern.Action) {
					if it.Ref != nil {
						a.openContextRawFor(&it, b.ID)
					}
				},
			},
			Align: ui.AlignCenter,
			Gap:   ui.GapSM,
			Children: ui.Nodes(
				ui.Text{Common: ui.Common{Key: fmt.Sprintf("item-%s-%d-label", b.ID, i), Basis: ui.BasisFrac(0.82)}, Spans: []ui.Span{{T: "↳ ", S: "muted"}, {T: it.Label}}, Truncate: ui.TruncateEnd},
				ui.Text{Common: ui.Common{Key: fmt.Sprintf("item-%s-%d-tokens", b.ID, i), Min: &ui.Bounds{W: ui.Ch(7)}}, Spans: []ui.Span{{T: ctxFmtTok(it.Tokens), S: "dim mono"}}, Wrap: ui.WrapNone},
			),
		})
	}
	if extra := len(items) - len(visible); extra > 0 {
		cat := b.ID
		rows = append(rows, ui.Row{
			Common: ui.Common{
				Key:   "more-" + b.ID,
				Role:  "topencode.context.item",
				Title: fmt.Sprintf("Show %d more", extra),
				OnClick: func(*tern.Action) {
					a.mu.Lock()
					if a.ctx.showAll == nil {
						a.ctx.showAll = map[string]bool{}
					}
					a.ctx.showAll[cat] = true
					a.mu.Unlock()
					a.render()
				},
			},
			Align: ui.AlignCenter,
			Children: ui.Nodes(
				ui.Text{Common: ui.Common{Key: "more-" + b.ID + "-label"}, Spans: []ui.Span{{T: "↳ ", S: "muted"}, {T: fmt.Sprintf("Show %d more", extra), S: "muted"}}},
			),
		})
	}
	if b.Count > int64(len(items)) && len(items) > 0 {
		rows = append(rows, ui.Row{
			Common: ui.Common{
				Key:     "rawall-" + b.ID,
				Role:    "topencode.context.item",
				Title:   "View all in Raw",
				OnClick: func(*tern.Action) { a.openContextRaw(nil) },
			},
			Align: ui.AlignCenter,
			Children: ui.Nodes(
				ui.Text{Common: ui.Common{Key: "rawall-" + b.ID + "-label"}, Spans: []ui.Span{{T: "↳ ", S: "muted"}, {T: fmt.Sprintf("Largest %d of %d · View all in Raw", len(items), b.Count), S: "muted"}}},
			),
		})
	}
	if len(rows) == 0 {
		return rows
	}
	return []tern.Element{ui.Col{Common: ui.Common{Key: "drilldown-" + b.ID}, Gap: ui.GapXS, Children: ui.Nodes(rows...)}}
}

func (a *App) ctxSelectHandler() func(string) {
	return func(rowID string) { a.contextSelect(rowID) }
}

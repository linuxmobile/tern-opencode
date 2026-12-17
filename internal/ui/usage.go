package ui

import (
	"fmt"
	"os"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

// openUsage floats the cache and usage sheet over the chat.
func (a *App) openUsage(title string) {
	a.mu.Lock()
	a.usageOpen = true
	a.usageTitle = title
	a.mu.Unlock()
	a.render()
}

// closeUsage dismisses the cache and usage sheet.
func (a *App) closeUsage() {
	a.mu.Lock()
	if !a.usageOpen {
		a.mu.Unlock()
		return
	}
	a.usageOpen = false
	a.mu.Unlock()
	a.render()
}

func pctText(p float64) string {
	s := fmt.Sprintf("%.1f%%", p)
	if s == "100.0%" {
		return "100%"
	}
	return s
}

func hitSpanStyle(p float64) string {
	switch {
	case p >= 90:
		return "mono success"
	case p < 50:
		return "mono warning"
	default:
		return "mono"
	}
}

func hitTone(p float64) ui.Tone {
	switch {
	case p >= 90:
		return ui.ToneSuccess
	case p < 50:
		return ui.ToneWarning
	default:
		return ""
	}
}

// usageNodeLocked builds the floating cache and usage sheet. Caller holds mu.
func (a *App) usageNodeLocked() tern.Element {
	if !a.usageOpen {
		return nil
	}
	m := &a.model
	nowMs := timeNowMs()
	ttlSeconds := int64(cacheTTLSeconds(m.Model, os.Getenv("TOPENCODE_CACHE_TTL")))
	stage, leftMs := cacheStage(m, ttlSeconds, nowMs)
	inPrice, _, cacheReadPrice, _, priced := a.modelPrices()
	savedUSD := m.cacheSavedUSD(inPrice, cacheReadPrice)
	hasCache := m.LastAtMs > 0 || m.CacheRead > 0 || m.CacheWrite > 0
	last := cacheReq{AtMs: m.LastAtMs, Input: m.LastInput, Read: m.LastRead, Write: m.LastWrite}

	head := "Cache & usage"
	if a.usageTitle == "context" {
		head = "Context & cache"
	}
	children := []tern.Element{}

	if !hasCache {
		children = append(children, ui.Empty{
			CommonWithoutTitle: ui.CommonWithoutTitle{Key: "usage-empty"},
			Title:              ui.T("No requests yet"),
			Text:               ui.T("Cache stats appear after the first model request in this session."),
		})
	} else {
		tiles := []ui.Stat{
			{Label: ui.T("Cache hit"), Value: ui.T(pctText(m.sessionHitPct())), Tone: hitTone(m.sessionHitPct()),
				Sub: ui.T("last request " + pctText(last.hitPct()))},
		}
		if priced && savedUSD >= 0.005 {
			tiles = append(tiles, ui.Stat{Label: ui.T("Saved by cache"), Value: ui.T(fmt.Sprintf("$%.2f", savedUSD)),
				Tone: ui.ToneSuccess, Sub: ui.T("at list prices")})
		}
		readSub := "this session"
		if m.CacheWrite > 0 {
			readSub = "written " + shortTokens(m.CacheWrite)
		}
		tiles = append(tiles, ui.Stat{Label: ui.T("Cache read"), Value: ui.T(shortTokens(m.CacheRead)), Sub: ui.T(readSub)})
		if m.ContextSize > 0 {
			tiles = append(tiles, ui.Stat{Label: ui.T("Context"),
				Value: ui.T(fmt.Sprintf("%d%%", m.ContextUsed*100/m.ContextSize)),
				Tone: func() ui.Tone {
					if frac := float64(m.ContextUsed) / float64(m.ContextSize); frac >= 0.9 {
						return ui.ToneError
					} else if frac >= 0.75 {
						return ui.ToneWarning
					}
					return ""
				}(),
				Sub: ui.T(shortTokens(int64(m.ContextUsed)) + " of " + shortTokens(int64(m.ContextSize)))})
		} else if m.Cost > 0 {
			tiles = append(tiles, ui.Stat{Label: ui.T("Cost"), Value: ui.T(fmt.Sprintf("$%.4f", m.Cost)), Sub: ui.T("this session")})
		}
		children = append(children, ui.Stats{Common: ui.Common{Key: "usage-stats"}, Items: tiles})

		badgeLabel := map[string]string{
			"warm": "warm", "expiring": "expires soon", "cold": "cold",
			"compacted": "reset by /compact", "unknown": "last request",
		}[stage]
		badgeTone := map[string]ui.Tone{
			"warm": ui.ToneSuccess, "expiring": ui.ToneWarning, "cold": ui.ToneError,
			"compacted": ui.ToneAccent, "unknown": ui.ToneMuted,
		}[stage]
		stageRow := []tern.Element{
			ui.Badge{Common: ui.Common{Key: "usage-stage-badge", Tone: badgeTone}, Text: "⛁ " + badgeLabel},
		}
		elapsedKey := "usage-stage-count"
		switch stage {
		case "warm", "expiring":
			tail := fmt.Sprintf("(%s tier)", cacheClock(ttlSeconds*1000))
			if cost, ok := a.rebuildUSD(); ok {
				tail += fmt.Sprintf(" · next turn after expiry rewrites ≈ $%.2f", cost)
			}
			stageRow = append(stageRow,
				ui.Text{Common: ui.Common{Key: "usage-stage-pre"}, Text: "cache expires in"},
				ui.Elapsed{Common: ui.Common{Key: elapsedKey}, Age: float64(-leftMs), Format: ui.ElapsedClock},
				ui.Text{Common: ui.Common{Key: "usage-stage-tail", Grow: 1}, Truncate: ui.TruncateEnd, Text: tail})
		case "cold":
			tail := fmt.Sprintf("ago · rebuild ≈ %s tokens", shortTokens(int64(m.ContextUsed)))
			if cost, ok := a.rebuildUSD(); ok {
				tail += fmt.Sprintf(" ≈ $%.2f", cost)
			}
			stageRow = append(stageRow,
				ui.Text{Common: ui.Common{Key: "usage-stage-pre", Tone: ui.ToneError}, Text: "expired"},
				ui.Elapsed{Common: ui.Common{Key: elapsedKey}, Age: float64(-leftMs), Format: ui.ElapsedClock},
				ui.Text{Common: ui.Common{Key: "usage-stage-tail", Grow: 1}, Truncate: ui.TruncateEnd, Text: tail})
		case "compacted":
			to := m.CompactedTo
			if to <= 0 {
				to = m.ContextUsed
			}
			line := fmt.Sprintf("reset by /compact: %s → %s tokens", shortTokens(int64(m.CompactedFrom)), shortTokens(int64(to)))
			if priced && m.CompactedFrom > to && cacheReadPrice > 0 {
				line += fmt.Sprintf(" · ~$%.2f less per turn", float64(m.CompactedFrom-to)*cacheReadPrice/1_000_000)
			}
			stageRow = append(stageRow, ui.Text{Common: ui.Common{Key: "usage-stage-line", Tone: ui.ToneAccent}, Text: line})
		default:
			stageRow = append(stageRow,
				ui.Elapsed{Common: ui.Common{Key: elapsedKey}, Age: float64(nowMs - m.LastAtMs), Format: ui.ElapsedClock},
				ui.Text{Common: ui.Common{Key: "usage-stage-tail", Tone: ui.ToneMuted, Grow: 1,
					Title: "OpenCode does not report this provider's cache lifetime. Set TOPENCODE_CACHE_TTL=300 in the shell that launches opencode to assume one."}, Truncate: ui.TruncateEnd,
					Text: "ago · expiry unknown"})
		}
		children = append(children, ui.Row{Common: ui.Common{Key: "usage-stage"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: ui.Nodes(stageRow...)})
		if stage == "cold" {
			children = append(children, ui.Text{Common: ui.Common{Key: "usage-stage-advice"},
				Text: "Your next message rewrites the prefix at the cache-write price. /compact first makes that rewrite smaller."})
		}

		donut := ui.Chart{
			Common: ui.Common{Key: "usage-donut", Title: fmt.Sprintf("read %s · write %s · uncached %s",
				shortTokens(m.LastRead), shortTokens(m.LastWrite), shortTokens(m.LastInput))},
			Kind:    ui.ChartDonut,
			Size:    ui.SizeSM,
			Caption: ui.T("last request"),
			Total:   ui.T(shortTokens(last.Input + last.Read + last.Write)),
			Series: []ui.Point{
				{Value: float64(m.LastRead), Label: "read", Token: "success"},
				{Value: float64(m.LastWrite), Label: "write", Token: "accent"},
				{Value: float64(m.LastInput), Label: "uncached", Token: "warning"},
			},
		}
		children = append(children, ui.Row{
			Common:   ui.Common{Key: "usage-split-row"},
			Align:    ui.AlignCenter,
			Children: ui.Nodes(donut),
		})

		if len(m.CacheHistory) > 0 {
			zero, hundred := 0.0, 100.0
			rows := make([]ui.TableRow, 0, len(m.CacheHistory))
			for i := len(m.CacheHistory) - 1; i >= 0; i-- {
				r := m.CacheHistory[i]
				when := "—"
				if r.AtMs > 0 {
					when = time.UnixMilli(r.AtMs).Format("15:04:05")
				}
				parts := cacheSplitParts(r)
				if len(parts) == 0 {
					parts = []ui.Part{{Value: 1, Token: "muted"}}
				}
				sparkVals := make([]float64, 0, i+1)
				for j := 0; j <= i; j++ {
					sparkVals = append(sparkVals, m.CacheHistory[j].hitPct())
				}
				rows = append(rows, ui.TableRow{
					ID: fmt.Sprintf("r%d-%d", i, r.AtMs),
					Cells: map[string]ui.Cell{
						"time":  ui.TextCell{Text: ui.T(when)},
						"hit":   ui.TextCell{Text: ui.Spans(ui.Span{T: pctText(r.hitPct()), S: hitSpanStyle(r.hitPct())})},
						"split": ui.MeterCell{Parts: parts},
						"read":  ui.T(shortTokens(r.Read)),
						"new":   ui.T(shortTokens(r.Input)),
						"trend": ui.SparkCell{Values: sparkVals, Tone: ui.ToneSuccess, Min: &zero, Max: &hundred},
					},
				})
			}
			children = append(children, ui.Table{
				Common: ui.Common{Key: "usage-requests"},
				Cols: []ui.Column{
					{ID: "time", Head: ui.T("Time"), Mono: true, Priority: 3},
					{ID: "hit", Head: ui.T("Hit"), Align: ui.AlignEnd, Mono: true, Priority: 8},
					{ID: "split", Head: ui.T("Split"), Priority: 1, Grow: 1},
					{ID: "read", Head: ui.T("Read"), Align: ui.AlignEnd, Mono: true, Priority: 5},
					{ID: "new", Head: ui.T("New"), Align: ui.AlignEnd, Mono: true, Priority: 4},
					{ID: "trend", Head: ui.T("Trend"), Priority: 2},
				},
				Rows: rows,
			})
		}
	}

	ctxStr := "unknown yet"
	if m.ContextSize > 0 {
		ctxStr = fmt.Sprintf("%d%% · %s of %s", m.ContextUsed*100/m.ContextSize, shortTokens(int64(m.ContextUsed)), shortTokens(int64(m.ContextSize)))
	}
	costStr := "—"
	if m.Cost > 0 {
		costStr = fmt.Sprintf("$%.4f", m.Cost)
	}
	mono := func(s string) ui.Rich { return ui.Spans(ui.Span{T: s, S: "mono"}) }
	children = append(children,
		ui.Text{Common: ui.Common{Key: "usage-session-head"}, Spans: []ui.Span{{T: "Session", S: "strong muted"}}},
		ui.KV{
			Common: ui.Common{Key: "usage-session"},
			Items: []ui.Pair{
				{K: ui.T("Session"), V: mono(a.getSession())},
				{K: ui.T("Title"), V: ui.T(m.Title)},
				{K: ui.T("Model"), V: mono(m.Model)},
				{K: ui.T("Mode"), V: ui.T(m.Mode)},
				{K: ui.T("Effort"), V: ui.T(m.Effort)},
				{K: ui.T("Context"), V: mono(ctxStr)},
				{K: ui.T("Cost"), V: mono(costStr)},
				{K: ui.T("Input total"), V: mono(shortTokens(m.TokInput))},
				{K: ui.T("Output total"), V: mono(shortTokens(m.TokOutput) + " (" + shortTokens(m.TokReasoning) + " reasoning)")},
			},
		})

	return ui.Overlay{
		Common: ui.Common{
			Key:     "usage",
			Role:    roleApp + ".usage",
			Actions: &ui.Actions{Outside: "close"},
			OnAction: map[string]func(*tern.Action){
				"close": func(*tern.Action) { a.closeUsage() },
			},
		},
		Anchor: ui.AnchorCenter,
		Size:   ui.SizeLG,
		Modal:  true,
		Head:   ui.T(head),
		Icon:   ui.IconGauge,
		Meta:   ui.T(m.Model),
		End: ui.Button{
			Common: ui.Common{
				Key:   "usage-close",
				Title: "Close",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { a.closeUsage() },
				},
			},
			Icon:    ui.IconX,
			Variant: ui.ButtonQuiet,
		},
		Children: ui.Nodes(ui.Scroll{
			Common:   ui.Common{Key: "usage-scroll", Grow: 1},
			Children: ui.Nodes(children...),
		}),
	}
}

// cacheSplitParts stacks read/write/uncached shares, dropping parts under
// 2% so the meter's rounded caps stay honest.
func cacheSplitParts(r cacheReq) []ui.Part {
	total := float64(r.Input + r.Read + r.Write)
	if total <= 0 {
		return nil
	}
	parts := []ui.Part{}
	for _, p := range []ui.Part{
		{Value: float64(r.Read) / total, Token: "success", Label: "read " + shortTokens(r.Read)},
		{Value: float64(r.Write) / total, Token: "accent", Label: "write " + shortTokens(r.Write)},
		{Value: float64(r.Input) / total, Token: "warning", Label: "uncached " + shortTokens(r.Input)},
	} {
		if p.Value >= 0.02 {
			parts = append(parts, p)
		}
	}
	return parts
}

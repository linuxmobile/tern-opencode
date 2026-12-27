package ui

import "strings"

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
var surfaceCSS = `
[data-role='topencode.notice'] { opacity: 0.72; }
[data-role='topencode.context.item'] { padding: 2px 6px; border-radius: 6px; }
[data-role='topencode.context.item']:hover { background: var(--l1); }
.sf-menu-pop { z-index: 100; }
[data-role='topencode.child.head'] { padding: 4px 0; }
.sf-row[data-role='omp.composer.bar'] { align-items: center; }
.sf-row[data-role='omp.composer.bar'] .sf-button { flex-shrink: 1; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-trigger { display: inline-flex; align-items: center; gap: 2px; flex-shrink: 1; min-width: 0; white-space: nowrap; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-anchor { align-self: center !important; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-caret { position: static; margin: 0; align-self: center; }
.sf-row[data-role='omp.composer.bar'] .sf-btn-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sf-row[data-role='omp.composer.bar'] .sf-menu[data-role='topencode.composer.mode'] { flex-shrink: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-menu[data-role='topencode.composer.mode'] .sf-menu-trigger { flex-shrink: 0; }
.sf-row[data-role='omp.composer.bar'] [data-role='topencode.composer.model'] { flex-shrink: 1; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] [data-role='topencode.composer.model'] .sf-text { min-width: 0; }
.sf-place { display: none !important; }
.sf-caption { display: none !important; }
.sf-row[data-role='omp.composer.bar'] [data-role='omp.composer.working'] { order: 9; }
.sf-row[data-role='omp.composer.bar'] [data-role='topencode.composer.send'] { flex-shrink: 0; order: 10; }

` + ctxHoverCSS()

// ctxHoverCSS dims the inactive categories while one is hovered in
// the context sheet. Tern keeps hover frontend-side (programs get no
// hover events), so the highlight is stylesheet-driven: :has(:hover)
// on the overlay dims sibling ledger rows, map tiles, and Added-chart
// bars, with no program round-trip. The dim state's transition
// carries a 250ms delay (hover intent: sweeping across items never
// dims, resting on one does) while the base transition has none, so
// leaving restores instantly. The bucket base selector carries
// `.sf-card` so it outranks the kit's card transition (box-shadow
// only), which otherwise leaves bucket opacity untransitioned and
// the delay dead. Chart bars carry their category in the title
// ("Shell · 2.2k"), which the selectors match.
func ctxHoverCSS() string {
	cats := []string{
		"shell", "files", "reasoning", "chat", "agents", "codemode",
		"media", "compaction", "notices", "skills", "cm_catalog", "mcp",
		"agents_local", "agents_global", "baseline", "unattributed",
	}
	var b strings.Builder
	b.WriteString(".sf-card[data-role='topencode.context.bucket'], .sf-card[data-id*='ctx-tile-'], [data-role='topencode.context.added'] span.b { transition: opacity .18s ease, filter .18s ease; }\n")
	for _, c := range cats {
		label := ctxMeta(c).Label
		barHover := "[data-role='topencode.context.added'] span.b[title^='" + label + " ·']:hover"
		has := ":has([data-id$='bucket-" + c + "']:hover, [data-id*='item-" + c + "-']:hover, [data-id$='ctx-tile-" + c + "']:hover, " + barHover + ")"
		b.WriteString("[data-role='topencode.context']" + has + " [data-role='topencode.context.bucket']:not([data-id$='bucket-" + c + "']),\n")
		b.WriteString("[data-role='topencode.context']" + has + " .sf-card[data-id*='ctx-tile-']:not([data-id$='ctx-tile-" + c + "']):not([data-id$='ctx-tile-__small']) { opacity: .45; filter: grayscale(1); transition: opacity .18s ease .25s, filter .18s ease .25s; }\n")
		b.WriteString("[data-role='topencode.context']" + has + " [data-role='topencode.context.added'] span.b:not([title^='" + label + " ·']) { opacity: .45; filter: grayscale(1); transition: opacity .18s ease .25s, filter .18s ease .25s; }\n")
	}
	return b.String()
}

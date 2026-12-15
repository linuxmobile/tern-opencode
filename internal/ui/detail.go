package ui

import (
	"fmt"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

// toolDetail is the immutable slice of a tool the detail surface draws,
// copied under the model lock.
type toolDetail struct {
	name     string
	title    string
	kind     string
	target   string
	status   string
	output   string
	diff     string
	diffPath string
	exit     int
	hasExit  bool
	tookMs   int64
	media    []entryAttachment
}

func (a *App) toolDetailLocked(toolID string) (toolDetail, bool) {
	tool := a.findToolLocked(toolID)
	if tool == nil {
		return toolDetail{}, false
	}
	return toolDetail{
		name:     tool.Name,
		title:    tool.Title,
		kind:     tool.Kind,
		target:   tool.Target,
		status:   tool.Status,
		output:   tool.Output,
		diff:     tool.Diff,
		diffPath: tool.DiffPath,
		exit:     tool.Exit,
		hasExit:  tool.HasExit,
		tookMs:   tool.TookMs,
		media:    append([]entryAttachment{}, tool.Media...),
	}, true
}

// openToolDetail shows one tool's full record in a screen surface.
func (a *App) openToolDetail(toolID string) {
	a.mu.Lock()
	if a.sess == nil {
		a.mu.Unlock()
		a.notice("tool detail unavailable")
		return
	}
	if a.detailToolID == toolID {
		a.mu.Unlock()
		return
	}
	tool, ok := a.toolDetailLocked(toolID)
	old := a.detailSurface
	a.detailToolID = toolID
	a.mu.Unlock()
	if !ok {
		a.notice("tool detail unavailable")
		return
	}
	if old != nil {
		_ = old.Remove()
	}
	title := tool.title
	if title == "" {
		title = tool.name
	}
	sf, err := a.sess.Open(tern.SurfaceOptions{
		Mode:    tern.Screen,
		InPlace: true,
		Title:   "Tool · " + title,
		Role:    roleApp + ".detail",
		Discard: true,
	})
	if err != nil {
		a.mu.Lock()
		a.detailToolID = ""
		a.mu.Unlock()
		a.notice("could not open tool detail: " + err.Error())
		return
	}
	a.mu.Lock()
	a.detailSurface = sf
	a.mu.Unlock()
	a.render()
}

// closeToolDetail dismisses the detail surface.
func (a *App) closeToolDetail() {
	a.mu.Lock()
	sf := a.detailSurface
	a.detailSurface = nil
	a.detailToolID = ""
	a.mu.Unlock()
	if sf != nil {
		_ = sf.Remove()
	}
	a.render()
}

// detailView builds the detail surface's view for the current tool.
func (a *App) detailView() (tern.View, bool) {
	a.mu.Lock()
	id := a.detailToolID
	d, ok := a.toolDetailLocked(id)
	a.mu.Unlock()
	if !ok {
		return tern.View{}, false
	}
	head := ui.Row{
		Common: ui.Common{Key: "detail-head", Role: roleApp + ".detail.head"},
		Children: ui.Nodes(
			ui.Button{
				Common: ui.Common{
					Key: "detail-back",
					OnAction: map[string]func(*tern.Action){
						"click": func(*tern.Action) { a.closeToolDetail() },
					},
				},
				Text: "← Back to chat",
				Keys: []string{"esc"},
			},
			ui.Text{Common: ui.Common{Role: roleApp + ".detail.title"}, Text: d.name},
			ui.Text{Common: ui.Common{Role: roleApp + ".detail.status", Tone: ui.ToneMuted}, Text: d.status},
		),
	}

	meta := []string{}
	if d.target != "" {
		meta = append(meta, d.target)
	}
	if d.hasExit {
		meta = append(meta, fmt.Sprintf("exit %d", d.exit))
	}
	if d.tookMs > 0 {
		meta = append(meta, fmt.Sprintf("%d ms", d.tookMs))
	}
	children := []tern.Element{head}
	if len(meta) > 0 {
		children = append(children, ui.Text{
			Common: ui.Common{Role: roleApp + ".detail.meta", Tone: ui.ToneMuted},
			Text:   joinMeta(meta),
		})
	}
	if d.diff != "" {
		children = append(children, ui.Diff{Path: d.diffPath, Text: d.diff})
	}
	if d.output != "" {
		tmp := &Tool{Name: d.name, Kind: d.kind, DiffPath: d.diffPath, Output: d.output}
		children = append(children, toolOutputNode(tmp))
	}
	for i, att := range d.media {
		children = append(children, toolMediaNode(fmt.Sprintf("detail-media-%d", i), att, nil))
	}
	if d.output == "" && d.diff == "" && len(d.media) == 0 {
		children = append(children, ui.Text{Common: ui.Common{Role: roleApp + ".detail.empty", Tone: ui.ToneMuted}, Text: "No output recorded."})
	}
	return tern.View{Main: ui.Nodes(
		ui.Card{
			Common:   ui.Common{Key: "detail", Role: roleApp + ".detail"},
			Head:     ui.T(d.titleOrName()),
			Children: ui.Nodes(children...),
		},
	)}, true
}

func (d toolDetail) titleOrName() string {
	if d.title != "" {
		return d.title
	}
	return d.name
}

func joinMeta(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += " · "
		}
		out += p
	}
	return out
}

package ui

import (
	"fmt"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

// toolDetail is the immutable slice of a tool the detail overlay draws,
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

// openToolDetail floats one tool's full record over the chat.
func (a *App) openToolDetail(toolID string) {
	a.mu.Lock()
	if a.detailToolID == toolID {
		a.mu.Unlock()
		return
	}
	if _, ok := a.toolDetailLocked(toolID); !ok {
		a.mu.Unlock()
		a.notice("tool detail unavailable")
		return
	}
	a.detailToolID = toolID
	a.shellDetail = ""
	a.shellFollow++
	a.mu.Unlock()
	a.render()
}

// closeToolDetail dismisses the floating record.
func (a *App) closeToolDetail() {
	a.mu.Lock()
	if a.detailToolID == "" {
		a.mu.Unlock()
		return
	}
	a.detailToolID = ""
	a.mu.Unlock()
	a.render()
}

// detailNodeLocked builds the floating record for the main layer: the
// shell view when one is open, else the tool record.
func (a *App) detailNodeLocked() tern.Element {
	if a.shellDetail != "" {
		if node := a.shellDetailNodeLocked(); node != nil {
			return node
		}
	}
	id := a.detailToolID
	if id == "" {
		return nil
	}
	d, ok := a.toolDetailLocked(id)
	if !ok {
		return nil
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
	children := []tern.Element{}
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
		children = append(children, ui.Text{
			Common: ui.Common{Role: roleApp + ".detail.empty", Tone: ui.ToneMuted},
			Text:   "No output recorded.",
		})
	}
	head := ui.Common{Key: "detail", Role: roleApp + ".detail"}
	ov := ui.Overlay{
		Common: head,
		Anchor: ui.AnchorCenter,
		Size:   ui.SizeLG,
		Modal:  true,
		Head:   ui.T(d.titleOrName()),
		Icon:   ui.IconTerminal,
		End: ui.Button{
			Common: ui.Common{
				Key:   "detail-close",
				Title: "Close",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { a.closeToolDetail() },
				},
			},
			Icon:    ui.IconX,
			Variant: ui.ButtonQuiet,
		},
		Children: ui.Nodes(ui.Scroll{
			Common:   ui.Common{Key: "detail-scroll", Grow: 1},
			Children: ui.Nodes(children...),
		}),
	}
	if d.status != "" {
		ov.Meta = ui.T(d.status)
	}
	return ov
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

package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	server "github.com/linuxmobile/tern-opencode/internal/server"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

const ctxMaxText = 120000
const ctxEncryptedThinking = "(Encrypted provider thinking — no readable text.)"

func truncateCtxText(s string) string {
	if len(s) > ctxMaxText {
		return s[:ctxMaxText] + "\n\n… (truncated)"
	}
	return s
}

func estSecTok(s string) int64 {
	if s == "" {
		return 0
	}
	return max(1, int64(float64(len(s))/3.1+0.5))
}

// openContextRaw opens the raw prompt view, optionally at the part a
// ledger item points to.
func (a *App) openContextRaw(item *server.ContextItem) {
	a.openContextRawFor(item, "")
}

func (a *App) openContextRawFor(item *server.ContextItem, bucket string) {
	sid := a.getSession()
	a.mu.Lock()
	a.rawOpen = true
	a.ctx.rawTarget = item
	a.ctx.rawBucket = bucket
	need := a.ctx.raw == nil || a.ctx.rawSid != sid
	a.mu.Unlock()
	if need {
		a.fetchContextRaw(sid)
	} else {
		a.mu.Lock()
		pos := 0
		if a.ctx.raw != nil {
			pos = findCtxRawPart(a.ctx.raw.Parts, item, bucket)
		}
		a.mu.Unlock()
		a.loadContextPart(pos)
	}
	a.render()
}

func (a *App) closeContextRaw() {
	a.mu.Lock()
	a.rawOpen = false
	a.mu.Unlock()
	a.render()
}

func (a *App) fetchContextRaw(sid string) {
	svc := a.svc
	a.mu.Lock()
	if a.ctx.rawFetch || sid == "" || svc == nil || !a.svcMode {
		if sid == "" || svc == nil || !a.svcMode {
			a.ctx.rawErr = ctxNoServiceMsg
		}
		a.mu.Unlock()
		a.render()
		return
	}
	a.ctx.rawFetch = true
	a.ctx.rawSid = sid
	a.ctx.rawErr = ""
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		raw, err := svc.ContextRaw(ctx, sid, true)
		a.mu.Lock()
		a.ctx.rawFetch = false
		if err != nil {
			a.ctx.rawErr = ctxUpgradeMsg
			a.mu.Unlock()
			a.render()
			return
		}
		a.ctx.raw = raw
		a.ctx.rawSid = sid
		target := a.ctx.rawTarget
		bucket := a.ctx.rawBucket
		a.mu.Unlock()
		pos := findCtxRawPart(raw.Parts, target, bucket)
		a.loadContextPart(pos)
		a.render()
	}()
}

func (a *App) loadContextPart(pos int) {
	a.mu.Lock()
	if a.ctx.raw == nil || pos < 0 || pos >= len(a.ctx.raw.Parts) {
		a.mu.Unlock()
		return
	}
	a.ctx.rawSel = pos
	a.ctx.toolTab = "all"
	if cached, ok := a.ctx.partCache[pos]; ok {
		a.ctx.part = cached
		a.ctx.partPos = pos
		a.ctx.partLoading = false
		a.ctx.partErr = ""
		a.mu.Unlock()
		a.render()
		return
	}
	part := a.ctx.raw.Parts[pos]
	sid := a.ctx.rawSid
	svc := a.svc
	a.ctx.partLoading = true
	a.mu.Unlock()
	go func() {
		detail, err := a.fetchPartDetail(sid, svc, part)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.rawOpen && a.ctx.rawSel == pos {
			a.ctx.partLoading = false
			if err != nil {
				a.ctx.partErr = err.Error()
				a.ctx.part = nil
			} else {
				a.ctx.part = detail
				a.ctx.partPos = pos
				a.ctx.partErr = ""
				if a.ctx.partCache == nil {
					a.ctx.partCache = map[int]*ctxPartDetail{}
				}
				if len(detail.Media) == 0 {
					a.ctx.partCache[pos] = detail
				}
			}
		}
	}()
	a.renderSoon()
}

func (a *App) renderSoon() {
	go func() {
		time.Sleep(50 * time.Millisecond)
		a.render()
	}()
}

func (a *App) fetchPartDetail(sid string, svc *server.Client, part server.ContextRawPart) (*ctxPartDetail, error) {
	if part.Text != "" {
		return &ctxPartDetail{Text: truncateCtxText(part.Text), Meta: "live server", Chars: part.Chars}, nil
	}
	ref := part.Ref
	if ref == nil {
		return nil, fmt.Errorf("Preview unavailable for this part.")
	}
	if ref.Kind == "system" || (ref.Kind == "instruction" && ref.MessageID == "") {
		if hit := a.findRawSystemText(ref, part); hit != "" {
			return &ctxPartDetail{Text: truncateCtxText(hit), Meta: "live server", Chars: part.Chars}, nil
		}
		if svc != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if u, err := svc.ContextUsage(ctx, sid, true); err == nil {
				for _, sp := range u.Prompt.System {
					if ctxPromptMatches(sp, ref, part) && sp.Text != "" {
						return &ctxPartDetail{Text: truncateCtxText(sp.Text), Meta: "live server · " + sp.Source, Chars: sp.Chars}, nil
					}
				}
			}
		}
		return nil, fmt.Errorf("%s", ctxUpgradeMsg)
	}
	if ref.Kind == "tools" {
		var texts []string
		a.mu.Lock()
		raw := a.ctx.raw
		a.mu.Unlock()
		if raw != nil {
			for _, p := range raw.Parts {
				if p.Slot == "tools" && p.Text != "" {
					texts = append(texts, fmt.Sprintf("=== %s (~%s tok) ===\n%s", p.Title, ctxFmtTok(p.Tokens), p.Text))
				}
			}
		}
		if len(texts) == 0 && svc != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if u, err := svc.ContextUsage(ctx, sid, true); err == nil {
				for _, tp := range u.Prompt.Tools {
					if tp.Text != "" {
						texts = append(texts, fmt.Sprintf("=== %s (~%s tok) ===\n%s", tp.Label, ctxFmtTok(tp.Tokens), tp.Text))
					}
				}
			}
		}
		if len(texts) == 0 {
			return nil, fmt.Errorf("Tool definitions are only available while the session workspace is mounted.")
		}
		return &ctxPartDetail{Text: truncateCtxText(strings.Join(texts, "\n\n")), Meta: "live server · tools.definitions[]", Chars: part.Chars}, nil
	}
	if ref.MessageID != "" {
		if svc == nil {
			return nil, fmt.Errorf("%s", ctxNoServiceMsg)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		msg, err := svc.SessionMessage(ctx, sid, ref.MessageID)
		if err != nil {
			return nil, err
		}
		return a.formatCtxMessagePart(msg, ref, part), nil
	}
	return nil, fmt.Errorf("%s", ctxUpgradeMsg)
}

func ctxPromptMatches(sp server.ContextPromptPart, ref *server.ContextRef, part server.ContextRawPart) bool {
	src := strings.ToLower(ref.Source)
	if ref.Index != nil && src != "" && strings.HasPrefix(strings.ToLower(sp.Source), src) {
		return true
	}
	if src != "" && strings.EqualFold(sp.Source, src) {
		return true
	}
	if part.Title != "" && strings.EqualFold(sp.Label, part.Title) {
		return true
	}
	return false
}

func (a *App) findRawSystemText(ref *server.ContextRef, part server.ContextRawPart) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx.raw == nil {
		return ""
	}
	src := strings.ToLower(ref.Source)
	for _, p := range a.ctx.raw.Parts {
		if p.Slot != "system" || p.Text == "" {
			continue
		}
		if ref.Index != nil && int64(*ref.Index) == p.Index && (src == "" || strings.HasPrefix(strings.ToLower(p.Wire), src) || (p.Ref != nil && strings.HasPrefix(strings.ToLower(p.Ref.Source), src))) {
			return p.Text
		}
		if src != "" && p.Ref != nil && strings.EqualFold(p.Ref.Source, ref.Source) {
			return p.Text
		}
		if part.Title != "" && strings.EqualFold(p.Title, part.Title) {
			return p.Text
		}
	}
	return ""
}

// formatCtxMessagePart renders one message-backed raw part's content.
func (a *App) formatCtxMessagePart(msg *server.Message, ref *server.ContextRef, part server.ContextRawPart) *ctxPartDetail {
	media := &ctxMediaCollector{a: a}
	var p *server.Part
	if ref.PartID != "" {
		for i := range msg.Content {
			if msg.Content[i].ID == ref.PartID {
				p = &msg.Content[i]
				break
			}
		}
	}
	if p == nil && ref.Index != nil && *ref.Index >= 0 && *ref.Index < len(msg.Content) {
		p = &msg.Content[*ref.Index]
	}
	if p == nil && ref.ToolName != "" {
		for i := range msg.Content {
			if msg.Content[i].Type == "tool" && msg.Content[i].Name == ref.ToolName {
				p = &msg.Content[i]
				break
			}
		}
	}

	switch {
	case p != nil && p.Type == "tool":
		return a.ctxToolDetail(p, media)
	case p != nil && p.Type == "reasoning":
		text := p.Text
		if text == "" {
			text = ctxEncryptedThinking
		}
		return &ctxPartDetail{Text: truncateCtxText(text), Meta: "thinking", Chars: part.Chars}
	case p != nil && p.Type == "text":
		return &ctxPartDetail{Text: truncateCtxText(p.Text), Meta: "assistant message", Chars: part.Chars}
	case ref.Kind == "compaction" || msg.Type == "compaction":
		return &ctxPartDetail{Text: truncateCtxText(ctxCompactionText(msg)), Meta: "compaction checkpoint summary", Chars: part.Chars}
	case part.Category == "media":
		return a.ctxMediaDetail(msg, ref, media, part)
	case part.Category == "skills" && msg.Type == "user" && len(msg.Skills) > 0:
		sk := ctxPickSkill(msg.Skills, ref)
		text := ""
		if sk != nil {
			text = sk.Text
		}
		return &ctxPartDetail{Text: truncateCtxText(text), Meta: "inline skill", Chars: part.Chars}
	case ref.Kind == "part" && part.Category == "reasoning":
		var texts []string
		for _, c := range msg.Content {
			if c.Type == "reasoning" && c.Text != "" {
				texts = append(texts, c.Text)
			}
		}
		text := strings.Join(texts, "\n\n")
		if text == "" {
			text = ctxEncryptedThinking
		}
		return &ctxPartDetail{Text: truncateCtxText(text), Meta: "thinking", Chars: part.Chars}
	case ref.Kind == "part" && part.Category == "chat" && len(msg.Content) > 0:
		var texts []string
		for _, c := range msg.Content {
			if c.Type == "text" && c.Text != "" {
				texts = append(texts, c.Text)
			}
		}
		return &ctxPartDetail{Text: truncateCtxText(strings.Join(texts, "\n\n")), Meta: "assistant message", Chars: part.Chars}
	default:
		text := ""
		if p != nil {
			if raw, err := json.MarshalIndent(p, "", "  "); err == nil {
				text = string(raw)
			}
		} else if msg.Text != "" {
			text = msg.Text
		} else if msg.Summary != "" {
			text = msg.Summary
		}
		meta := msg.Type
		if meta == "" {
			meta = "message"
		}
		return &ctxPartDetail{Text: truncateCtxText(text), Meta: meta, Chars: part.Chars}
	}
}

func ctxPickSkill(skills []server.MessageSkill, ref *server.ContextRef) *server.MessageSkill {
	if ref.Name != "" {
		for i := range skills {
			if skills[i].Name == ref.Name {
				return &skills[i]
			}
		}
	}
	if ref.Index != nil && *ref.Index >= 0 && *ref.Index < len(skills) {
		return &skills[*ref.Index]
	}
	if len(skills) > 0 {
		return &skills[0]
	}
	return nil
}

func ctxCompactionText(msg *server.Message) string {
	if msg.Summary != "" {
		text := msg.Summary
		var meta struct {
			Subagents []struct {
				ID     string `json:"id"`
				Agent  string `json:"agent"`
				Status string `json:"status"`
				Title  string `json:"title"`
			} `json:"subagents"`
			Recent string `json:"recent"`
		}
		if len(msg.Metadata) > 0 {
			_ = json.Unmarshal(msg.Metadata, &meta)
		}
		if len(meta.Subagents) > 0 {
			lines := make([]string, 0, len(meta.Subagents))
			for _, s := range meta.Subagents {
				lines = append(lines, fmt.Sprintf("- %s (%s, %s): %s", s.ID, s.Agent, s.Status, s.Title))
			}
			text += "\n\n── SUBAGENTS ──\n" + strings.Join(lines, "\n")
		}
		return text
	}
	if len(msg.Native) > 0 {
		var native struct {
			Messages json.RawMessage `json:"messages"`
		}
		if json.Unmarshal(msg.Native, &native) == nil && len(native.Messages) > 0 {
			return string(native.Messages)
		}
		return string(msg.Native)
	}
	return ""
}

// ctxToolDetail formats one tool part into input/output/error sections.
func (a *App) ctxToolDetail(p *server.Part, media *ctxMediaCollector) *ctxPartDetail {
	st := p.State
	inpRaw := "{}"
	outRaw := ""
	errRaw := ""
	if st != nil {
		if len(st.Input) > 0 {
			var obj map[string]any
			if json.Unmarshal(st.Input, &obj) == nil {
				if code, ok := obj["code"].(string); ok {
					inpRaw = code
				} else if pretty, err := json.MarshalIndent(obj, "", "  "); err == nil {
					inpRaw = string(pretty)
				} else {
					inpRaw = string(st.Input)
				}
			} else {
				inpRaw = string(st.Input)
			}
		}
		var outs []string
		for _, c := range st.Content {
			if c.Type == "text" {
				outs = append(outs, c.Text)
			} else {
				media.addContent(c, p.Name)
				label := c.Mime
				if label == "" {
					label = c.Type
				}
				ph := "[" + label
				if c.Name != "" {
					ph += ": " + c.Name
				}
				outs = append(outs, ph+"]")
			}
		}
		outRaw = strings.Join(outs, "\n")
		if len(st.Error) > 0 && string(st.Error) != "null" {
			if pretty, err := json.MarshalIndent(json.RawMessage(st.Error), "", "  "); err == nil {
				errRaw = string(pretty)
			} else {
				errRaw = string(st.Error)
			}
		}
	}
	inT, outT, errT := truncateCtxText(inpRaw), truncateCtxText(outRaw), truncateCtxText(errRaw)
	text := "── INPUT ──\n" + inT + "\n\n── OUTPUT ──\n" + outT
	if errT != "" {
		text += "\n\n── ERROR ──\n" + errT
	}
	return &ctxPartDetail{
		Text: text, Meta: p.Name, Tool: true,
		InText: inT, OutText: outT, ErrText: errT,
		InTok: estSecTok(inpRaw), OutTok: estSecTok(outRaw), ErrTok: estSecTok(errRaw),
		Chars: int64(len(inpRaw) + len(outRaw) + len(errRaw)),
		Media: media.list,
	}
}

func (a *App) ctxMediaDetail(msg *server.Message, ref *server.ContextRef, media *ctxMediaCollector, part server.ContextRawPart) *ctxPartDetail {
	files := msg.Files
	idx := -1
	if ref.Index != nil {
		idx = *ref.Index
	} else if ref.Idx != nil {
		idx = *ref.Idx
	}
	var pick *server.MessageFile
	nonText := 0
	for i := range files {
		if files[i].Mime == "" || files[i].Mime == "text/plain" || files[i].Mime == "application/x-directory" {
			continue
		}
		if i == idx || (ref.Name != "" && files[i].Name == ref.Name) {
			pick = &files[i]
		}
		nonText++
	}
	if pick == nil {
		// First non-text file or tool-content media.
		for i := range files {
			if files[i].Mime != "" && files[i].Mime != "text/plain" && files[i].Mime != "application/x-directory" {
				pick = &files[i]
				break
			}
		}
	}
	label := "media attachment"
	if pick != nil {
		media.addFile(*pick)
		if strings.HasPrefix(pick.Mime, "image/") {
			label = "image attachment"
		} else {
			label = strings.SplitN(pick.Mime, "/", 2)[0] + " attachment"
		}
	} else {
		for _, c := range msg.Content {
			if c.Type == "tool" && c.State != nil {
				for _, cc := range c.State.Content {
					if cc.Type != "text" {
						media.addContent(cc, c.Name)
					}
				}
			}
		}
	}
	_ = nonText
	return &ctxPartDetail{Text: truncateCtxText(label), Meta: label, Chars: part.Chars, Media: media.list}
}

// ctxMediaCollector gathers a detail's media as attachments,
// registering image blobs for display.
type ctxMediaCollector struct {
	a    *App
	list []entryAttachment
}

func (m *ctxMediaCollector) add(att entryAttachment) {
	if att.Mime == "" {
		return
	}
	// Bound the count like the reference reader.
	if len(m.list) >= 8 {
		return
	}
	name := att.Name
	if name == "" {
		name = "image"
	}
	att.Name = name
	if att.Blob == "" && strings.HasPrefix(att.Mime, "image/") && att.Data != "" && m.a != nil && m.a.sess != nil {
		if raw, err := base64.StdEncoding.DecodeString(att.Data); err == nil {
			if id, err := m.a.sess.Blob(raw, att.Mime); err == nil {
				att.Blob = id
				att.Data = ""
			}
		}
	}
	m.list = append(m.list, att)
}

func (m *ctxMediaCollector) addContent(c server.Part, fallbackName string) {
	name := c.Name
	if name == "" {
		name = fallbackName
	}
	if att, ok := mediaFromURI(name, firstNonEmpty(c.URI, c.URL), c.Mime); ok {
		m.add(att)
	}
}

func (m *ctxMediaCollector) addFile(f server.MessageFile) {
	att := entryAttachment{Name: f.Name, Mime: f.Mime, Data: f.Data}
	if att.Data == "" && f.Mention != nil {
		_ = f
	}
	m.add(att)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// findCtxRawPart locates the raw part a ledger item points at.
func findCtxRawPart(parts []server.ContextRawPart, item *server.ContextItem, bucket string) int {
	if len(parts) == 0 {
		return 0
	}
	if item == nil {
		return 0
	}
	ref := item.Ref
	label := strings.ToLower(item.Label)
	if ref != nil {
		src := strings.ToLower(ref.Source)
		name := strings.ToLower(ref.Name)
		switch ref.Kind {
		case "system":
			for i, p := range parts {
				if p.Slot != "system" {
					continue
				}
				if src != "" && ref.Index != nil && p.Ref != nil && strings.EqualFold(p.Ref.Source, ref.Source) && p.Ref.Index != nil && *p.Ref.Index == *ref.Index {
					return i
				}
			}
			if src == "" || ref.Index != nil && *ref.Index == 0 {
				for i, p := range parts {
					if p.Wire == "system[0]" {
						return i
					}
				}
			}
			for i, p := range parts {
				if p.Slot == "system" && src != "" && ((p.Ref != nil && strings.EqualFold(p.Ref.Source, ref.Source)) || strings.Contains(strings.ToLower(p.Wire), src)) {
					return i
				}
			}
			for i, p := range parts {
				if p.Slot == "system" {
					return i
				}
			}
		case "tools":
			for i, p := range parts {
				if p.Slot == "tools" && name != "" && ((p.Ref != nil && strings.EqualFold(p.Ref.Name, ref.Name)) || strings.Contains(strings.ToLower(p.Title), name)) {
					return i
				}
			}
			for i, p := range parts {
				if p.Slot == "tools" {
					return i
				}
			}
		}
		if ref.MessageID != "" {
			var byMid []int
			for i, p := range parts {
				if p.Ref != nil && p.Ref.MessageID == ref.MessageID {
					byMid = append(byMid, i)
				}
			}
			if len(byMid) > 0 {
				if ref.PartID != "" {
					for _, i := range byMid {
						if parts[i].Ref.PartID == ref.PartID {
							return i
						}
					}
				}
				if ref.Index != nil {
					for _, i := range byMid {
						if parts[i].Ref.Index != nil && *parts[i].Ref.Index == *ref.Index {
							return i
						}
					}
				}
				if ref.ToolName != "" {
					for _, i := range byMid {
						if parts[i].Ref.ToolName == ref.ToolName || strings.Contains(strings.ToLower(parts[i].Wire), strings.ToLower(ref.ToolName)) {
							return i
						}
					}
				}
				if name != "" {
					for _, i := range byMid {
						if strings.EqualFold(parts[i].Ref.Name, ref.Name) || strings.Contains(strings.ToLower(parts[i].Title), name) {
							return i
						}
					}
				}
				if bucket != "" {
					for _, i := range byMid {
						if parts[i].Category == bucket {
							return i
						}
					}
				}
				for _, i := range byMid {
					if parts[i].Ref.Kind == ref.Kind {
						return i
					}
				}
				return byMid[0]
			}
		}
		if ref.Kind == "instruction" {
			for i, p := range parts {
				if p.Slot != "system" {
					continue
				}
				if src != "" && ref.Index != nil && p.Ref != nil && strings.EqualFold(p.Ref.Source, ref.Source) && p.Ref.Index != nil && *p.Ref.Index == *ref.Index {
					return i
				}
				if label != "" && strings.EqualFold(p.Title, item.Label) {
					return i
				}
				if label != "" && strings.Contains(strings.ToLower(p.Title), label) {
					return i
				}
				if bucket != "" && p.Category == bucket {
					return i
				}
			}
		}
	}
	if label != "" {
		for i, p := range parts {
			if (bucket == "" || p.Category == bucket) && strings.EqualFold(p.Title, item.Label) {
				return i
			}
		}
		for i, p := range parts {
			if (bucket == "" || p.Category == bucket) && strings.Contains(strings.ToLower(p.Title), label) {
				return i
			}
		}
	}
	if bucket != "" {
		for i, p := range parts {
			if p.Category == bucket {
				return i
			}
		}
	}
	return 0
}

func (a *App) contextRawSelect(pos int) {
	a.loadContextPart(pos)
}

func (a *App) contextRawStep(delta int) {
	a.mu.Lock()
	pos := a.ctx.rawSel + delta
	n := 0
	if a.ctx.raw != nil {
		n = len(a.ctx.raw.Parts)
	}
	a.mu.Unlock()
	if n == 0 {
		return
	}
	if pos < 0 {
		pos = 0
	}
	if pos > n-1 {
		pos = n - 1
	}
	a.loadContextPart(pos)
}

func (a *App) contextRawCopy() {
	a.mu.Lock()
	d := a.ctx.part
	tab := a.ctx.toolTab
	a.mu.Unlock()
	if d == nil {
		return
	}
	text := d.Text
	if d.Tool {
		switch tab {
		case "input":
			text = d.InText
		case "output":
			text = d.OutText
		case "error":
			text = d.ErrText
		}
	}
	if text != "" {
		a.writeClipboard(text)
	}
}

// rawContextNodeLocked builds the raw-context modal. Caller holds mu.
func (a *App) rawContextNodeLocked() tern.Element {
	if !a.rawOpen {
		return nil
	}
	raw := a.ctx.raw
	var body tern.Element
	if raw == nil {
		msg := "Loading raw context…"
		if a.ctx.rawErr != "" {
			msg = a.ctx.rawErr
		}
		body = ui.Text{Common: ui.Common{Key: "raw-loading", Tone: ui.ToneMuted}, Text: msg}
	} else {
		body = a.ctxRawBodyLocked(raw)
	}
	return ui.Overlay{
		Common: ui.Common{
			Key:     "context-raw",
			Role:    roleApp + ".context.raw",
			Actions: &ui.Actions{Outside: "close"},
			OnAction: map[string]func(*tern.Action){
				"close": func(*tern.Action) { a.closeContextRaw() },
			},
		},
		Anchor: ui.AnchorCenter,
		Size:   ui.SizeFull,
		Modal:  true,
		Head:   ui.T("Raw context"),
		End: ui.Button{
			Common: ui.Common{
				Key:   "raw-close",
				Title: "Close",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { a.closeContextRaw() },
				},
			},
			Icon:    ui.IconX,
			Variant: ui.ButtonQuiet,
		},
		Children: ui.Nodes(ui.Col{Common: ui.Common{Key: "raw-body"}, Gap: ui.GapMD, Children: ui.Nodes(body)}),
	}
}

func (a *App) ctxRawBodyLocked(raw *server.ContextRaw) tern.Element {
	filter := a.ctx.rawFilter
	if filter == "" {
		filter = "all"
	}
	tab := func(id, label string) tern.Element {
		active := filter == id
		return ui.Button{
			Common: ui.Common{
				Key:   "raw-filter-" + id,
				Title: label,
				OnClick: func(*tern.Action) {
					a.mu.Lock()
					a.ctx.rawFilter = id
					a.mu.Unlock()
					a.render()
				},
			},
			Text:    label,
			On:      active,
			Variant: ui.ButtonQuiet,
			Size:    ui.SizeSM,
		}
	}
	summary := fmt.Sprintf("%d parts · %s", len(raw.Parts), ctxFmtTok(raw.MeasuredPrompt))
	if raw.MeasuredPrompt <= 0 {
		var tot int64
		for _, p := range raw.Parts {
			tot += p.Tokens
		}
		summary = fmt.Sprintf("%d parts · ~%s", len(raw.Parts), ctxFmtTok(tot))
	}
	filterBar := ui.Row{
		Common: ui.Common{Key: "raw-filter-bar"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			tab("all", "All"),
			tab("system", "System"),
			tab("tools", "Tools"),
			tab("messages", "Messages"),
			ui.Text{Common: ui.Common{Key: "raw-summary", Grow: 1}, Spans: []ui.Span{{T: summary, S: "dim mono"}}},
		),
	}

	tape := a.ctxTapeLocked(raw)
	readout := a.ctxTapeReadoutLocked(raw)

	rail := a.ctxRailLocked(raw, filter)
	detail := a.ctxDetailLocked(raw)
	main := ui.Row{
		Common:   ui.Common{Key: "raw-main"},
		Gap:      ui.GapMD,
		Align:    ui.AlignStart,
		Children: ui.Nodes(rail, detail),
	}
	return ui.Col{
		Common:   ui.Common{Key: "raw-col"},
		Gap:      ui.GapMD,
		Children: ui.Nodes(filterBar, tape, readout, main),
	}
}

func (a *App) ctxTapeLocked(raw *server.ContextRaw) tern.Element {
	var total int64
	for _, p := range raw.Parts {
		total += p.Tokens
	}
	if total <= 0 {
		total = raw.MeasuredPrompt
	}
	if total <= 0 {
		return ui.Meter{Common: ui.Common{Key: "raw-tape"}}
	}
	sel := a.ctx.rawSel
	minShare := 0.003
	if len(raw.Parts) > 180 {
		minShare = 0.011
	} else if len(raw.Parts) > 80 {
		minShare = 0.006
	}
	type bin struct {
		slot   string
		weight int64
		maxW   int64
		rep    int
		hasSel bool
	}
	var bins []bin
	for i, p := range raw.Parts {
		w := max(1, p.Tokens)
		isSel := i == sel
		if !isSel && len(bins) > 0 {
			prev := &bins[len(bins)-1]
			if !prev.hasSel && prev.slot == p.Slot && float64(w)/float64(total) < minShare && float64(prev.weight)/float64(total) < minShare*2.4 {
				prev.weight += w
				if w > prev.maxW {
					prev.maxW = w
					prev.rep = i
				}
				continue
			}
		}
		bins = append(bins, bin{slot: p.Slot, weight: w, maxW: w, rep: i, hasSel: isSel})
	}
	var parts []ui.Part
	for _, b := range bins {
		rep := raw.Parts[b.rep]
		parts = append(parts, ui.Part{
			Value: float64(b.weight) / float64(total),
			Token: ctxMeta(rep.Category).Token,
			Label: rep.Title,
		})
	}
	return ui.Meter{
		Common: ui.Common{Key: "raw-tape", Title: "Wire order"},
		Parts:  parts,
	}
}

func (a *App) ctxTapeReadoutLocked(raw *server.ContextRaw) tern.Element {
	if a.ctx.rawSel < 0 || a.ctx.rawSel >= len(raw.Parts) {
		return ui.Row{Common: ui.Common{Key: "raw-readout"}}
	}
	p := raw.Parts[a.ctx.rawSel]
	var total int64
	for _, x := range raw.Parts {
		total += x.Tokens
	}
	pct := ""
	if total > 0 {
		pct = fmt.Sprintf("%d%%", p.OffsetTokens*100/total)
	}
	return ui.Row{
		Common: ui.Common{Key: "raw-readout"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Text{Common: ui.Common{Key: "raw-readout-title", Grow: 1}, Spans: []ui.Span{
				{T: p.Title, S: "muted"},
				{T: " " + ctxFmtTok(p.Tokens), S: "dim mono"},
			}, Truncate: ui.TruncateEnd},
			ui.Text{Common: ui.Common{Key: "raw-readout-pct"}, Spans: []ui.Span{{T: pct, S: "dim mono"}}},
		),
	}
}

func (a *App) ctxRailLocked(raw *server.ContextRaw, filter string) tern.Element {
	slotCount := map[string]int{}
	slotTok := map[string]int64{}
	for _, p := range raw.Parts {
		slotCount[p.Slot]++
		slotTok[p.Slot] += p.Tokens
	}
	var rows []ui.TableRow
	selected := ""
	lastSlot := ""
	for i, p := range raw.Parts {
		if filter != "all" && p.Slot != filter {
			continue
		}
		if p.Slot != lastSlot {
			lastSlot = p.Slot
			label := map[string]string{"system": "System", "tools": "Tools", "messages": "Messages"}[p.Slot]
			if label == "" {
				label = p.Slot
			}
			rows = append(rows, ui.TableRow{
				ID: "h:" + p.Slot,
				Cells: map[string]ui.Cell{
					"name":   ui.TextCell{Text: ui.Spans(ui.Span{T: fmt.Sprintf("%s  %d", label, slotCount[p.Slot]), S: "muted strong"})},
					"tokens": ui.T(ctxFmtTok(slotTok[p.Slot])),
				},
			})
		}
		rowID := fmt.Sprintf("p:%d", i)
		if i == a.ctx.rawSel {
			selected = rowID
		}
		tok := "—"
		if p.Tokens > 0 {
			tok = ctxFmtTok(p.Tokens)
		}
		rows = append(rows, ui.TableRow{
			ID: rowID,
			Cells: map[string]ui.Cell{
				"name":   ui.TextCell{Dot: ctxMeta(p.Category).Tone, Text: ui.T(p.Title)},
				"tokens": ui.T(tok),
			},
		})
	}
	return ui.Table{
		Common: ui.Common{
			Key:   "raw-rail",
			Basis: ui.BasisFrac(0.3),
			OnSelect: func(ev *tern.Select) {
				var pos int
				if _, err := fmt.Sscanf(ev.Item, "p:%d", &pos); err == nil {
					a.contextRawSelect(pos)
				}
			},
		},
		Selectable: true,
		Selected:   selected,
		Cols: []ui.Column{
			{ID: "name", Grow: 1, Priority: 5},
			{ID: "tokens", Align: ui.AlignEnd, Mono: true, Priority: 9},
		},
		Rows:  rows,
		Empty: ui.T("No parts in this section."),
	}
}

func (a *App) ctxDetailLocked(raw *server.ContextRaw) tern.Element {
	if a.ctx.rawSel < 0 || a.ctx.rawSel >= len(raw.Parts) {
		return ui.Card{
			Common:   ui.Common{Key: "raw-detail", Grow: 1},
			Children: ui.Nodes(ui.Text{Common: ui.Common{Key: "raw-detail-empty", Tone: ui.ToneMuted}, Text: "Select a part to inspect."}),
		}
	}
	p := raw.Parts[a.ctx.rawSel]
	meta := ctxMeta(p.Category)
	sub := p.Wire
	if p.Tokens > 0 {
		sub += fmt.Sprintf(" · ~%s tok", ctxFmtTok(p.Tokens))
	} else {
		sub += " · request-time"
	}
	help := ""
	if p.Chars > 0 {
		help = fmt.Sprintf("%d chars", p.Chars)
	}
	if p.OffsetTokens > 0 {
		if help != "" {
			help += " · "
		}
		help += fmt.Sprintf("offset ~%s tok", ctxFmtTok(p.OffsetTokens))
	}
	if p.Meta != "" {
		if help != "" {
			help += " · "
		}
		help += p.Meta
	}
	stepBtn := func(key, label, glyph string, enabled bool, delta int) tern.Element {
		b := ui.Button{
			Common: ui.Common{Key: key, Title: label, OnClick: func(*tern.Action) { a.contextRawStep(delta) }},
			Text:   glyph, Variant: ui.ButtonQuiet, Size: ui.SizeSM,
		}
		if !enabled {
			b.Disabled = ui.Off
		}
		return b
	}
	d := a.ctx.part
	copyDisabled := d == nil || a.ctx.partLoading || a.ctx.partPos != a.ctx.rawSel
	copyBtn := ui.Button{
		Common: ui.Common{Key: "raw-copy", Title: "Copy", OnClick: func(*tern.Action) { a.contextRawCopy() }},
		Icon:   ui.IconCopy, Text: "Copy", Variant: ui.ButtonQuiet, Size: ui.SizeSM,
	}
	if copyDisabled {
		copyBtn.Disabled = ui.Off
	}
	tab := a.ctx.toolTab
	header := ui.Row{
		Common: ui.Common{Key: "raw-detail-head"},
		Align:  ui.AlignCenter,
		Gap:    ui.GapSM,
		Children: ui.Nodes(
			ui.Icon{Common: ui.Common{Key: "raw-detail-icon", Tone: meta.Tone}, Name: meta.Icon},
			ui.Col{
				Common: ui.Common{Key: "raw-detail-titles", Grow: 1},
				Gap:    ui.GapXS,
				Children: ui.Nodes(
					ui.Text{Common: ui.Common{Key: "raw-detail-title"}, Spans: []ui.Span{{T: p.Title, S: "strong"}}, Truncate: ui.TruncateEnd},
					ui.Text{Common: ui.Common{Key: "raw-detail-sub", Tone: ui.ToneMuted, Title: help}, Text: sub, Truncate: ui.TruncateEnd},
				),
			},
			stepBtn("raw-prev", "Previous part", "‹", a.ctx.rawSel > 0, -1),
			stepBtn("raw-next", "Next part", "›", a.ctx.rawSel < len(raw.Parts)-1, 1),
			copyBtn,
		),
	}

	kids := []tern.Element{header}
	if d != nil && d.Tool {
		kids = append(kids, a.ctxToolTabsLocked(d, tab))
	}
	// Body.
	bodyKids := []tern.Element{}
	switch {
	case a.ctx.partLoading && (d == nil || a.ctx.partPos != a.ctx.rawSel):
		bodyKids = append(bodyKids, ui.Text{Common: ui.Common{Key: "raw-detail-loading", Tone: ui.ToneMuted}, Text: "Loading…"})
	case a.ctx.partErr != "" && (d == nil || a.ctx.partPos != a.ctx.rawSel):
		bodyKids = append(bodyKids, ui.Text{Common: ui.Common{Key: "raw-detail-err", Tone: ui.ToneMuted}, Text: a.ctx.partErr})
	case d == nil:
		bodyKids = append(bodyKids, ui.Text{Common: ui.Common{Key: "raw-detail-none", Tone: ui.ToneMuted}, Text: "Loading…"})
	default:
		bodyKids = append(bodyKids, a.ctxPartBodyLocked(d, tab)...)
	}
	kids = append(kids, ui.Scroll{
		Common:   ui.Common{Key: "raw-detail-scroll", Grow: 1, Max: &ui.Bounds{W: ui.Frac(1)}},
		Children: ui.Nodes(ui.Col{Common: ui.Common{Key: "raw-detail-body", Max: &ui.Bounds{W: ui.Frac(1)}}, Gap: ui.GapMD, Children: ui.Nodes(bodyKids...)}),
	})
	return ui.Card{
		Common:   ui.Common{Key: "raw-detail", Grow: 1, Basis: ui.BasisFrac(0.68), Max: &ui.Bounds{W: ui.Frac(1)}},
		Children: ui.Nodes(ui.Col{Common: ui.Common{Key: "raw-detail-col", Max: &ui.Bounds{W: ui.Frac(1)}}, Gap: ui.GapMD, Children: ui.Nodes(kids...)}),
	}
}

func (a *App) ctxToolTabsLocked(d *ctxPartDetail, tab string) tern.Element {
	if tab == "" {
		tab = "all"
	}
	sec := func(id, label string, tok int64, danger bool) tern.Element {
		text := label
		if tok > 0 {
			text += " " + ctxFmtTok(tok)
		}
		b := ui.Button{
			Common: ui.Common{
				Key: "raw-tool-tab-" + id, Title: label,
				OnClick: func(*tern.Action) {
					a.mu.Lock()
					if id == "all" || a.ctx.toolTab == id {
						a.ctx.toolTab = "all"
					} else {
						a.ctx.toolTab = id
					}
					a.mu.Unlock()
					a.render()
				},
			},
			Text: text, On: tab == id, Variant: ui.ButtonQuiet, Size: ui.SizeSM,
		}
		if danger {
			b.Common.Tone = ui.ToneError
		}
		return b
	}
	kids := []tern.Element{sec("all", "All", 0, false), sec("input", "Input", d.InTok, false), sec("output", "Output", d.OutTok, false)}
	if d.ErrText != "" {
		kids = append(kids, sec("error", "Error", d.ErrTok, true))
	}
	return ui.Row{
		Common:   ui.Common{Key: "raw-tool-tabs"},
		Gap:      ui.GapXS,
		Children: ui.Nodes(kids...),
	}
}

func (a *App) ctxPartBodyLocked(d *ctxPartDetail, tab string) []tern.Element {
	media := []tern.Element{}
	for i, att := range d.Media {
		media = append(media, toolMediaNode(fmt.Sprintf("raw-media-%d", i), att, nil))
	}
	code := func(key, text string) tern.Element {
		return ui.Text{Common: ui.Common{Key: key, Max: &ui.Bounds{W: ui.Frac(1)}}, Spans: []ui.Span{{T: text, S: "mono"}}}
	}
	if d.Tool {
		switch tab {
		case "input":
			return append([]tern.Element{code("raw-in", emptyOr(d.InText))}, media...)
		case "output":
			return append([]tern.Element{code("raw-out", emptyOr(d.OutText))}, media...)
		case "error":
			return []tern.Element{code("raw-err", d.ErrText)}
		default:
			kids := []tern.Element{
				ui.Text{Common: ui.Common{Key: "raw-sec-in", Tone: ui.ToneMuted}, Text: "Input"},
				code("raw-in", emptyOr(d.InText)),
				ui.Text{Common: ui.Common{Key: "raw-sec-out", Tone: ui.ToneMuted}, Text: "Output"},
				code("raw-out", emptyOr(d.OutText)),
			}
			kids = append(kids, media...)
			if d.ErrText != "" {
				kids = append(kids,
					ui.Text{Common: ui.Common{Key: "raw-sec-err", Tone: ui.ToneError}, Text: "Error"},
					code("raw-err", d.ErrText))
			}
			return kids
		}
	}
	kids := []tern.Element{}
	if d.Text != "" {
		kids = append(kids, code("raw-text", d.Text))
	}
	kids = append(kids, media...)
	return kids
}

func emptyOr(s string) string {
	if s == "" {
		return "(empty)"
	}
	return s
}

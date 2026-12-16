package ui

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

const (
	composerID      = "composer"
	composerFocusID = "dock.composer-col.body.composer"
	roleApp         = "topencode"
)

// diffstat renders a tool head's +N −N fact from its diff text.
func diffstat(diff string) string {
	add, del := 0, 0
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			add++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			del++
		}
	}
	switch {
	case add > 0 && del > 0:
		return fmt.Sprintf("+%d −%d", add, del)
	case add > 0:
		return fmt.Sprintf("+%d", add)
	case del > 0:
		return fmt.Sprintf("−%d", del)
	}
	return ""
}

// toolOutputNode picks the body kind for one tool's output: terminal
// output stays ansi, file content stays code in its file's grammar.
func toolOutputNode(t *Tool) tern.Element {
	shell := t.Kind == "execute"
	name := strings.ToLower(t.Name)
	if name == "bash" || name == "shell" || name == "exec" {
		shell = true
	}
	if shell {
		return ui.Ansi{Common: ui.Common{Key: "out"}, Text: t.Output}
	}
	code := ui.Code{Common: ui.Common{Key: "out"}, Text: t.Output, Lang: "text"}
	path := t.DiffPath
	if path == "" && t.TargetKind == "path" {
		path = t.Target
	}
	if path != "" {
		code.Path = path
		if ext := strings.TrimPrefix(filepath.Ext(path), "."); ext != "" {
			code.Lang = ext
		}
	}
	return code
}

func toolStatus(status string) ui.RunState {
	switch status {
	case "completed":
		return ui.Done
	case "failed":
		return ui.Errored
	case "cancelled":
		return ui.Cancelled
	case "in_progress", "pending", "running":
		return ui.Running
	default:
		return ui.Pending
	}
}

// handlers are the app callbacks a rendered view routes events to.
type handlers struct {
	approve       func(toolID, act, scope string)
	change        func(item string, value any)
	act           func(act, item string, values map[string]any)
	selectQ       func(item string)
	pickCommand   func(name string)
	pickFile      func(path string)
	unstage       func(index int)
	attach        func()
	pickResume    func(id string)
	resumeSelect  func(id string)
	openChild     func(toolID string)
	openDetail    func(toolID string)
	openShell     func(shellID string)
	stopShell     func(shellID string)
	closeChild    func()
	reconnect     func()
	compSel       string
	compDismiss   string
	compSelect    func(id string)
	queue         []queuedPrompt
	dequeue       func(ref string)
	trayOpen      func(ref string)
	trayStop      func(ref string)
	trayOK        bool
	suggest       func(text string)
	plusPick      func(act string)
	plusOpen      bool
	setModel      func(v string)
	setMode       func(v string)
	openModels    func()
	modelSelect   func(id string)
	modelPick     func(id string)
	modeOpen      bool
	modeActive    string
	plusActive    string
	shellsOpen    bool
	shellsActive  string
	sendNow       func()
	stopTurn      func()
	cycleMode     func()
	focusEditor   func(id string)
	thoughtOpen   map[string]bool
	toggleThought func(key string)
	detail        tern.Element
	version       string
	logoBlob      string
	// foldPrompt draws the next user entry as a folded task section.
	foldPrompt bool
}

// attachmentNode renders one sent attachment as a tile or chip.
func attachmentNode(key string, att entryAttachment) tern.Element {
	node := ui.Attachment{
		CommonWithoutActions: ui.CommonWithoutActions{Key: key},
		Name:                 att.Name,
		Mime:                 att.Mime,
		Path:                 att.Path,
		Blob:                 att.Blob,
	}
	if att.Size > 0 {
		size := att.Size
		node.Size = &size
	}
	if att.Blob != "" {
		node.Variant = ui.AttachmentTile
	}
	return node
}

// toolMediaNode renders one file a tool result carried: a native
// image (blob, height-bounded, click to zoom) for pictures, an
// attachment chip for anything else.
func toolMediaNode(key string, att entryAttachment, t *Tool) tern.Element {
	if att.Name == "" && t != nil {
		p := t.DiffPath
		if p == "" && t.TargetKind == "path" {
			p = t.Target
		}
		if p != "" {
			att.Name = filepath.Base(p)
		}
	}
	if att.Blob != "" && strings.HasPrefix(att.Mime, "image/") {
		return ui.Image{
			Common: ui.Common{Key: key, Max: &ui.Bounds{H: ui.Lines(16)}},
			Blob:   att.Blob,
			Alt:    att.Name,
			Path:   att.Path,
		}
	}
	return attachmentNode(key, att)
}

func scopeValue(v any) string {
	s, _ := v.(string)
	return s
}

func approvedChip(t *Tool) ui.Approval {
	switch t.Approved {
	case "once":
		return ui.ApprovedOnce
	case "session":
		return ui.ApprovedSession
	case "always":
		return ui.ApprovedAlways
	case "denied":
		return ui.Denied
	}
	return ""
}

func hasKind(options []ApprovalOption, kind string) bool {
	for _, o := range options {
		if o.Kind == kind {
			return true
		}
	}
	return false
}

// entryKey is an entry's stable node key: its upstream ID when it
// has one (snapshot parts, streamed segments), else its position.
func entryKey(prefix string, e Entry, i int) string {
	if e.ID != "" {
		return prefix + "-" + e.ID
	}
	return fmt.Sprintf("%s%d", prefix, i)
}

// firstLine returns the first non-empty line, shortened for a head.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return truncateRunes(line, 80)
		}
	}
	return ""
}

func nodeKeyOf(node tern.Element) string {
	switch n := node.(type) {
	case ui.Message:
		return n.Key
	case ui.Col:
		return n.Key
	case ui.Text:
		return n.Key
	case ui.Card:
		return n.Key
	case ui.Checklist:
		return n.Key
	case ui.Tool:
		return n.Key
	}
	return ""
}

func withNodeKey(node tern.Element, key string) tern.Element {
	switch n := node.(type) {
	case ui.Message:
		n.Key = key
		return n
	case ui.Col:
		n.Key = key
		return n
	case ui.Text:
		n.Key = key
		return n
	case ui.Card:
		n.Key = key
		return n
	case ui.Checklist:
		n.Key = key
		return n
	case ui.Tool:
		n.Key = key
		return n
	}
	return node
}

func entryNode(i int, e Entry, h handlers, cwd string) tern.Element {
	switch e.Kind {
	case EntryUser:
		children := []tern.Element{}
		for j, att := range e.Attachments {
			children = append(children, attachmentNode(fmt.Sprintf("u%d-a%d", i, j), att))
		}
		if e.Text != "" {
			children = append(children, ui.Text{Text: e.Text})
		}
		if h.foldPrompt {
			head := ui.T("Task prompt")
			if first := firstLine(e.Text); first != "" {
				head = ui.Spans(
					ui.Span{T: "Task prompt"},
					ui.Span{T: " \u00b7 " + first, S: "muted"},
				)
			}
			return ui.Section{
				Common:      ui.Common{Key: entryKey("u", e, i) + "-task", Role: "topencode.child.task"},
				Head:        head,
				Collapsible: true,
				Collapsed:   true,
				Children:    ui.Nodes(children...),
			}
		}
		return ui.Message{
			CommonWithoutActions: ui.CommonWithoutActions{
				Key:   entryKey("u", e, i),
				Role:  "topencode.user",
				Props: map[string]any{"chatPart": "prompt"},
			},
			Variant:  ui.MessageBubble,
			Side:     ui.MessageEnd,
			Author:   "You",
			Children: ui.Nodes(children...),
		}
	case EntryReply:
		props := map[string]any{"chatPart": "reply"}
		if e.Interrupted {
			props["interrupted"] = true
		}
		if e.StartedMs > 0 {
			props["at"] = e.StartedMs
		}
		return ui.Message{
			CommonWithoutActions: ui.CommonWithoutActions{
				Key:   entryKey("r", e, i),
				Role:  "topencode.assistant",
				Props: props,
			},
			Side:    ui.MessageStart,
			Author:  "OpenCode",
			Actions: []ui.IconAction{{Act: "copy", Icon: "clipboard", Title: "Copy"}},
			Pending: e.Streaming,
			Children: ui.Nodes(ui.Md{
				Common: ui.Common{Key: "body"},
				Text:   e.Text,
				Stream: e.Streaming,
				Cwd:    cwd,
			}),
		}
	case EntryThought:
		props := map[string]any{}
		if e.Streaming {
			props["live"] = true
		}
		if e.StartedMs > 0 && e.FinishedMs >= e.StartedMs {
			props["took"] = e.FinishedMs - e.StartedMs
		}
		wrapProps := map[string]any{"chatPart": "reply"}
		if e.StartedMs > 0 {
			wrapProps["at"] = e.StartedMs
		}
		key := entryKey("t", e, i)
		open := true
		if v, ok := h.thoughtOpen[key]; ok {
			open = v
		}
		label := "Thought"
		if e.StartedMs > 0 && e.FinishedMs >= e.StartedMs {
			label += fmt.Sprintf(" \u00b7 %.1fs", float64(e.FinishedMs-e.StartedMs)/1000)
		}
		head := ui.Button{
			Common: ui.Common{
				Key:   "head",
				Role:  "topencode.thinking.head",
				Title: "Show or hide the thought",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) {
						if h.toggleThought != nil {
							h.toggleThought(key)
						}
					},
				},
			},
			Text:    label,
			Icon:    ui.IconChev,
			Variant: ui.ButtonQuiet,
		}
		if !open {
			head.Icon = ui.IconChevR
		}
		children := []tern.Element{head}
		if open {
			children = append(children, ui.Col{
				Common: ui.Common{Key: "body", Role: "topencode.thinking", Props: props},
				Children: ui.Nodes(ui.Md{
					Common: ui.Common{Key: "text"},
					Text:   e.Text,
					Stream: e.Streaming,
					Cwd:    cwd,
				}),
			})
		}
		return ui.Col{
			Common: ui.Common{
				Key:   key,
				Props: wrapProps,
			},
			Children: ui.Nodes(children...),
		}
	case EntryPlan:
		return planChecklist(entryKey("plan", e, i), e.Plan, ui.ChecklistFull)
	case EntryNotice:
		return ui.Text{
			Common: ui.Common{
				Key:   entryKey("n", e, i),
				Role:  "topencode.notice",
				Tone:  ui.ToneMuted,
				Props: map[string]any{"chatPart": "notice"},
			},
			Text: e.Text,
		}
	case EntryCommand:
		children := []tern.Element{}
		for _, d := range e.Diffs {
			children = append(children, ui.Diff{Path: d.Path, Text: d.Text})
		}
		if e.Text != "" {
			children = append(children, ui.Code{Text: e.Text, Lang: "text"})
		}
		if e.Button != "" {
			children = append(children, ui.Button{
				Common: ui.Common{
					Key: fmt.Sprintf("c%d-btn", i),
					OnAction: map[string]func(*tern.Action){
						"click": func(*tern.Action) { h.reconnect() },
					},
				},
				Text: e.Button,
			})
		}
		return ui.Card{
			Common: ui.Common{
				Key:   entryKey("c", e, i),
				Role:  "topencode.command",
				Props: map[string]any{"chatPart": "note"},
			},
			Head:     ui.T(e.Title),
			Children: ui.Nodes(children...),
		}
	case EntryTool:
		return toolElement(e.Tool, h, true)
	}
	return ui.Text{Text: e.Text}
}

func toolElement(t *Tool, h handlers, collapsed bool) tern.Element {
	children := []tern.Element{}
	if t.Diff != "" {
		children = append(children, ui.Diff{Path: t.DiffPath, Text: t.Diff, Stream: toolStatus(t.Status) == ui.Running})
	}
	if t.Output != "" {
		children = append(children, toolOutputNode(t))
	}
	for j, att := range t.Media {
		children = append(children, toolMediaNode(fmt.Sprintf("media-%d", j), att, t))
	}
	if t.ChildID != "" {
		toolID := t.ID
		children = append(children, ui.Button{
			Common: ui.Common{
				Key: "tool-" + t.ID + "-child",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { h.openChild(toolID) },
				},
			},
			Text: "View subagent chat",
		})
	}
	title := t.Title
	if title == "" {
		title = t.Name
	}
	targetKind := ui.TargetKind(t.TargetKind)
	if targetKind == "" {
		targetKind = ui.TargetPath
	}
	target := t.Target
	if target == "" {
		target = t.DiffPath
	}
	status := toolStatus(t.Status)
	if t.ShellRunning {
		status = ui.Running
	}
	tool := ui.Tool{
		CommonWithoutTitle: ui.CommonWithoutTitle{
			Key:   "tool-" + t.ID,
			Role:  "topencode.tool." + t.Name,
			Href:  t.Href,
			Props: map[string]any{"at": t.StartedMs},
			OnAction: map[string]func(*tern.Action){
				"allow":  func(act *tern.Action) { h.approve(t.ID, "allow", scopeValue(act.Value)) },
				"always": func(act *tern.Action) { h.approve(t.ID, "always", scopeValue(act.Value)) },
				"deny":   func(act *tern.Action) { h.approve(t.ID, "deny", "") },
				"detail": func(*tern.Action) {
					if h.openDetail != nil {
						h.openDetail(t.ID)
					}
				},
				"child": func(*tern.Action) {
					if h.openChild != nil {
						h.openChild(t.ID)
					}
				},
				"shell": func(*tern.Action) {
					if h.openShell != nil {
						h.openShell(t.ShellID)
					}
				},
				"stop-shell": func(*tern.Action) {
					if h.stopShell != nil {
						h.stopShell(t.ShellID)
					}
				},
			},
			OnActivate: func(ev *tern.Activate) {
				switch ev.Item {
				case "child":
					h.openChild(t.ID)
				case "detail":
					if h.openDetail != nil {
						h.openDetail(t.ID)
					}
				case "shell":
					if h.openShell != nil {
						h.openShell(t.ShellID)
					}
				case "stop-shell":
					if h.stopShell != nil {
						h.stopShell(t.ShellID)
					}
				}
			},
		},
		Name:        t.Name,
		Title:       ui.T(title),
		Target:      ui.T(target),
		TargetKind:  targetKind,
		Status:      status,
		Collapsible: true,
		Collapsed:   &collapsed,
		Approved:    approvedChip(t),
		Intent:      t.Intent,
		Children:    ui.Nodes(children...),
	}
	if stat := diffstat(t.Diff); stat != "" {
		tool.Meta = []ui.Rich{ui.T(stat)}
	}
	if t.HasExit && t.Exit != 0 {
		tool.Exit = t.Exit
	}
	switch {
	case t.ShellRunning:
		if t.StartedMs > 0 {
			age := float64(max(0, time.Now().UnixMilli()-t.StartedMs))
			tool.Age = &age
		}
	default:
		switch t.Status {
		case "completed", "failed", "cancelled":
			if t.TookMs > 0 {
				took := float64(t.TookMs)
				tool.Took = &took
			}
		default:
			if t.StartedMs > 0 {
				age := float64(max(0, time.Now().UnixMilli()-t.StartedMs))
				tool.Age = &age
			}
		}
	}
	if t.ChildID != "" {
		tool.Tools = append(tool.Tools, ui.PickerAction{ID: "child", Label: "Subagent"})
	}
	if t.ShellID != "" {
		tool.Tools = append(tool.Tools, ui.PickerAction{ID: "shell", Label: "Shell output"})
		if t.ShellRunning {
			tool.Tools = append(tool.Tools, ui.PickerAction{ID: "stop-shell", Label: "Stop shell", Danger: true})
		}
	}
	tool.Tools = append(tool.Tools, ui.PickerAction{ID: "detail", Label: "Details"})
	if t.Awaiting {
		tool.Status = ui.Asking
		tool.Ask = &ui.ToolAsk{Text: "Allow " + title + "?", Allow: "Allow", Deny: "Deny"}
		if !hasKind(t.AskOptions, "allow_always") {
			tool.Ask.Always = ui.NoAlways
		}
	}
	return tool
}

// welcomeNode renders the empty-transcript hero: lockup and starters.
func welcomeNode(m *Model, h handlers) tern.Element {
	version := ""
	if h.version != "" {
		version = "v" + strings.TrimPrefix(h.version, "v") + " \u00b7 native surface"
	}
	suggestions := ui.Suggestions{
		Common: ui.Common{
			Key:  "welcome-suggestions",
			Role: "topencode.welcome.suggestions",
			OnActivate: func(ev *tern.Activate) {
				h.suggest(ev.Item)
			},
		},
		Variant: ui.SuggestChips,
		Items: []ui.Suggestion{
			{ID: "Explain this codebase: what it does, its layout, and how to run it.", Text: "Explain this codebase"},
			{ID: "Review my recent changes and flag anything risky.", Text: "Review my recent changes"},
			{ID: "Run the tests and fix any failures.", Text: "Run the tests"},
		},
	}
	var logoNode tern.Element
	if h.logoBlob != "" {
		logoNode = ui.Image{
			Common: ui.Common{Key: "logo", Role: "topencode.logo"},
			Blob:   h.logoBlob,
			Alt:    "OpenCode",
			W:      52,
			H:      52,
		}
	} else {
		logoNode = ui.Icon{
			Common: ui.Common{Key: "logo", Tone: ui.ToneAccent},
			Name:   ui.IconSparkle,
		}
	}
	brandCol := ui.Col{
		Common: ui.Common{Key: "mark", Role: "omp.welcome.mark"},
		Children: ui.Nodes(
			ui.Text{
				Common: ui.Common{Key: "wordmark", Role: "omp.welcome.wordmark"},
				Spans:  []ui.Span{{T: "OpenCode", S: "strong"}},
				Wrap:   ui.WrapNone,
			},
			ui.Text{
				Common: ui.Common{Key: "version", Role: "omp.welcome.version"},
				Spans:  []ui.Span{{T: version, S: "dim mono"}},
				Wrap:   ui.WrapNone,
			},
		),
	}
	lockup := ui.Row{
		Common:   ui.Common{Key: "lockup", Role: "omp.welcome.lockup"},
		Align:    ui.AlignCenter,
		Gap:      ui.GapMD,
		Children: ui.Nodes(logoNode, brandCol),
	}
	return ui.Card{
		Common: ui.Common{Key: "welcome", Role: "omp.welcome", Props: map[string]any{"chatPart": "welcome"}},
		Children: ui.Nodes(
			lockup,
			suggestions,
		),
	}
}

// galleryNode renders one run's tool-result media as the reads
// gallery: pictures as blob images in a wrapping row, files as
// chips. Tern draws the pictures over the run's fold head.
func galleryNode(idx int, media []entryAttachment) tern.Element {
	pics := []tern.Element{}
	files := []tern.Element{}
	seen := map[string]bool{}
	for _, att := range media {
		dedupeKey := att.Path
		if dedupeKey == "" {
			dedupeKey = att.Blob
		}
		if dedupeKey == "" {
			dedupeKey = att.Name + "|" + att.Mime
		}
		if dedupeKey != "|" && seen[dedupeKey] {
			continue
		}
		seen[dedupeKey] = true
		key := fmt.Sprintf("reads%d-%d", idx, len(pics)+len(files))
		if att.Blob != "" && strings.HasPrefix(att.Mime, "image/") {
			caption := att.Path
			if caption == "" {
				caption = att.Name
			}
			peek := ui.Hovercard{Element: ui.Col{
				Common: ui.Common{Role: "omp.reads.peek"},
				Children: ui.Nodes(
					ui.Image{Blob: att.Blob, Alt: att.Name, W: float64(att.W), H: float64(att.H)},
					ui.Text{Text: caption, Truncate: ui.TruncateMiddle},
				),
			}}
			pics = append(pics, ui.Image{
				Common: ui.Common{Key: key, Role: "omp.reads.image", Max: &ui.Bounds{H: ui.Lines(6)}, Hovercard: peek},
				Blob:   att.Blob,
				Alt:    att.Name,
				Path:   att.Path,
				W:      float64(att.W),
				H:      float64(att.H),
			})
		} else {
			files = append(files, attachmentNode(key, att))
		}
	}
	children := []tern.Element{}
	if len(pics) > 0 {
		children = append(children, ui.Row{
			Common:   ui.Common{Key: fmt.Sprintf("reads%d-images", idx), Role: "omp.reads.images"},
			Wrap:     true,
			Children: ui.Nodes(pics...),
		})
	}
	if len(files) > 0 {
		children = append(children, ui.Row{
			Common:   ui.Common{Key: fmt.Sprintf("reads%d-files", idx), Role: "omp.reads.files"},
			Gap:      ui.GapSM,
			Wrap:     true,
			Children: ui.Nodes(files...),
		})
	}
	return ui.Col{
		Common: ui.Common{
			Key:  fmt.Sprintf("reads%d", idx),
			Role: "omp.reads",
		},
		Gap:      ui.GapSM,
		Children: ui.Nodes(children...),
	}
}

func transcript(m *Model, h handlers) []tern.Element {
	if len(m.Entries) == 0 {
		m.dirtyFrom = 0
		return []tern.Element{welcomeNode(m, h)}
	}
	if m.transcriptCache != nil && m.transcriptSeq == m.entriesSeq {
		return m.transcriptCache
	}
	nodes := make([]tern.Element, 0, len(m.Entries))
	var runMedia []entryAttachment
	galleryIdx := 0
	seenKeys := map[string]int{}
	from := 0
	if m.dirtyFrom > 0 && m.dirtyFrom == len(m.Entries)-1 && m.tailLen == len(m.Entries) &&
		m.transcriptCache != nil && m.tailAt <= len(m.transcriptCache) {
		from = m.dirtyFrom
		nodes = append(nodes, m.transcriptCache[:m.tailAt]...)
		runMedia = append(runMedia, m.tailRun...)
		galleryIdx = m.tailGallery
		seenKeys = maps.Clone(m.tailSeen)
		if seenKeys == nil {
			seenKeys = map[string]int{}
		}
	}
	foldPrompt := h.foldPrompt && from == 0
	tailAt := len(nodes)
	var tailRun []entryAttachment
	tailGallery := galleryIdx
	var tailSeen map[string]int
	flushSibling := func() {
		if len(runMedia) == 0 {
			return
		}
		nodes = append(nodes, galleryNode(galleryIdx, runMedia))
		galleryIdx++
		runMedia = nil
	}
	for i := from; i < len(m.Entries); i++ {
		e := m.Entries[i]
		if i == len(m.Entries)-1 {
			tailAt = len(nodes)
			tailRun = append([]entryAttachment(nil), runMedia...)
			tailGallery = galleryIdx
			tailSeen = maps.Clone(seenKeys)
		}
		if e.Kind == EntryTool && e.Tool != nil {
			runMedia = append(runMedia, e.Tool.Media...)
		}
		eh := h
		eh.foldPrompt = false
		if foldPrompt && e.Kind == EntryUser {
			eh.foldPrompt = true
			foldPrompt = false
		}
		node := entryNode(i, e, eh, m.Dir)
		if len(runMedia) > 0 && (e.Kind == EntryReply || e.Kind == EntryUser) {
			gallery := galleryNode(galleryIdx, runMedia)
			galleryIdx++
			runMedia = nil
			if e.Kind == EntryReply {
				if msg, ok := node.(ui.Message); ok {
					msg.Children = append([]tern.Element{gallery}, msg.Children...)
					node = msg
				} else {
					nodes = append(nodes, gallery)
				}
			} else {
				nodes = append(nodes, gallery)
			}
		}
		if key := nodeKeyOf(node); key != "" {
			if n := seenKeys[key]; n > 0 {
				node = withNodeKey(node, fmt.Sprintf("%s#%d", key, n+1))
			}
			seenKeys[key]++
		}
		nodes = append(nodes, node)
	}
	flushSibling()
	m.transcriptCache = nodes
	m.transcriptSeq = m.entriesSeq
	m.tailLen = len(m.Entries)
	m.tailAt = tailAt
	m.tailRun = tailRun
	m.tailGallery = tailGallery
	m.tailSeen = tailSeen
	m.dirtyFrom = len(m.Entries)
	return nodes
}

// freezeNode resolves el into a plain tern.Node with generic props, so the
// SDK's compile skips the per-node JSON marshal/decode on every render.
func freezeNode(el tern.Element) tern.Element {
	if el == nil {
		return nil
	}
	n := el.Node()
	if len(n.Children) > 0 {
		children := make([]tern.Element, len(n.Children))
		for i, c := range n.Children {
			children[i] = freezeNode(c)
		}
		n.Children = children
	}
	if len(n.Slots) > 0 {
		slots := make(map[string]tern.Element, len(n.Slots))
		for k, v := range n.Slots {
			slots[k] = freezeNode(v)
		}
		n.Slots = slots
	}
	return n
}

// frozenTranscript returns the transcript as frozen nodes, rebuilt only
// when the transcript cache is, and only from the first dirty entry on.
func frozenTranscript(m *Model, h handlers) []tern.Element {
	dirty := m.dirtyFrom
	nodes := transcript(m, h)
	if len(m.Entries) == 0 {
		return nodes
	}
	if m.frozenCache != nil && m.frozenSeq == m.transcriptSeq {
		return m.frozenCache
	}
	from := 0
	if dirty > 0 && dirty == len(m.Entries)-1 && m.tailLen == len(m.Entries) &&
		m.frozenCache != nil && m.tailAt <= len(m.frozenCache) {
		from = m.tailAt
	}
	if from > len(nodes) {
		from = len(nodes)
	}
	if from > len(m.frozenCache) {
		from = len(m.frozenCache)
	}
	frozen := make([]tern.Element, 0, len(nodes))
	frozen = append(frozen, m.frozenCache[:from]...)
	for i := from; i < len(nodes); i++ {
		frozen = append(frozen, freezeNode(nodes[i]))
	}
	m.frozenCache = frozen
	m.frozenSeq = m.transcriptSeq
	return frozen
}

// renderChild builds the drill-in view: back bar plus the child transcript.
func renderChild(m *Model, h handlers) tern.View {
	h.foldPrompt = true
	head := ui.Row{
		Common: ui.Common{Key: "child-head", Role: "topencode.child.head"},
		Children: ui.Nodes(
			ui.Button{
				Common: ui.Common{
					Key: "child-back",
					OnAction: map[string]func(*tern.Action){
						"click": func(*tern.Action) { h.closeChild() },
					},
				},
				Text: "← Back to chat",
				Keys: []string{"esc"},
			},
			ui.Text{Common: ui.Common{Role: "topencode.child.title"}, Text: m.Title},
		),
	}
	nodes := append([]tern.Element{head}, transcript(m, h)...)
	return tern.View{Main: ui.Nodes(nodes...)}
}

func composerNode(m *Model, sendable bool, pending []stagedAttachment, h handlers, ask, readonly bool) tern.Element {
	children := []tern.Element{}
	if len(pending) > 0 {
		chips := make([]tern.Element, 0, len(pending))
		for i, st := range pending {
			idx := i
			size := int64(len(st.Data))
			chips = append(chips, ui.Attachment{
				CommonWithoutActions: ui.CommonWithoutActions{
					Key: fmt.Sprintf("staged-%d", i),
					OnAction: map[string]func(*tern.Action){
						"remove": func(*tern.Action) { h.unstage(idx) },
					},
				},
				Name:      st.Name,
				Mime:      st.Mime,
				Variant:   ui.AttachmentPill,
				Size:      &size,
				Blob:      st.Blob,
				Removable: true,
			})
		}
		children = append(children, ui.Row{
			Common:   ui.Common{Key: "staged", Props: map[string]any{"composerPart": "attachments"}},
			Children: ui.Nodes(chips...),
		})
	}
	if meter := contextMeter(m); meter != nil {
		children = append(children, meter)
	}
	displayText, cursor16 := editorDisplay(m, h)
	children = append(children,
		ui.Row{
			Common: ui.Common{Key: "body", Role: "omp.composer.line"},
			Align:  ui.AlignStart,
			Children: ui.Nodes(ui.Editor{
				Common: ui.Common{
					Key:  composerID,
					Grow: 1,
					OnFocus: func(ev *tern.Focus) {
						if h.focusEditor != nil {
							h.focusEditor(ev.ID)
						}
					},
					OnAction: map[string]func(*tern.Action){
						"send": func(*tern.Action) { h.sendNow() },
						"stop": func(*tern.Action) { h.stopTurn() },
					},
				},
				Field: ui.Field{
					Text:        displayText,
					Cursor:      &cursor16,
					Placeholder: ui.T("Ask anything, / for commands, @ for context…"),
					Sendable:    sendable,
					Readonly:    readonly,
				},
				MaxLines: MaxDraftLines,
			}),
		},
		barNode(m, h, sendable),
	)
	props := map[string]any{"composerPart": "composer"}
	if ask {
		props["ask"] = true
	}
	return ui.Col{
		Common: ui.Common{
			Key:   "composer-col",
			Role:  "omp.editor",
			Props: props,
		},
		Children: ui.Nodes(children...),
	}
}

// barBadge renders one composer-bar badge, falling back to a placeholder
// label while the value is unknown.
func barBadge(role, text, fallback string) []tern.Element {
	if text == "" {
		text = fallback
	}
	if text == "" {
		return nil
	}
	return []tern.Element{ui.Badge{Common: ui.Common{Role: role}, Text: text}}
}

// sendBarButton is the bar's bottom-right send/stop button.
func sendBarButton(m *Model, sendable bool, h handlers) ui.Button {
	if m.Working {
		return ui.Button{
			Common: ui.Common{
				Key:   "bar-send",
				Role:  "topencode.composer.send",
				Title: "Stop turn",
				OnClick: func(*tern.Action) {
					if h.stopTurn != nil {
						h.stopTurn()
					}
				},
			},
			Icon: ui.IconStop,
		}
	}
	b := ui.Button{
		Common: ui.Common{
			Key:   "bar-send",
			Role:  "topencode.composer.send",
			Title: "Send",
			OnClick: func(*tern.Action) {
				if h.sendNow != nil {
					h.sendNow()
				}
			},
		},
		Icon:    ui.IconArrowUp,
		Variant: ui.ButtonPrimary,
	}
	if !sendable || strings.TrimSpace(m.Draft) == "" {
		b.Disabled = ui.Off
	}
	return b
}

func boolPtr(b bool) *bool { return &b }

func plusMenuItems() []ui.MenuEntry {
	return []ui.MenuEntry{
		ui.MenuItem{ID: "attach", Label: "Images and files", Icon: ui.IconImage},
		ui.MenuItem{ID: "commands", Label: "Commands", Icon: ui.IconSlash, Keys: []string{"/"}},
		ui.MenuItem{ID: "context", Label: "Context", Keys: []string{"@"}},
		ui.MenuItem{ID: "shell", Label: "Shell command", Icon: ui.IconTerminal, Keys: []string{"!"}},
	}
}

// plusMenu is the bar's native + dropdown.
func plusMenu(h handlers) tern.Element {
	return ui.Menu{
		Common: ui.Common{
			Key:   "bar-plus",
			Title: "Add to prompt",
			Props: map[string]any{"composerPart": "extras"},
		},
		Icon:    ui.IconPlus,
		Trigger: ui.ButtonQuiet,
		Variant: ui.MenuDense,
		Open:    h.plusOpen,
		Active:  h.plusActive,
		Items:   plusMenuItems(),
	}
}

func effortLevel(id string) ui.EffortLevel {
	switch strings.ToLower(id) {
	case "auto":
		return ui.EffortAuto
	case "off", "none":
		return ui.EffortOff
	case "minimal":
		return ui.EffortMinimal
	case "low":
		return ui.EffortLow
	case "medium":
		return ui.EffortMedium
	case "default":
		return ui.EffortAuto
	case "high":
		return ui.EffortHigh
	case "xhigh", "x-high":
		return ui.EffortXHigh
	case "max":
		return ui.EffortMax
	case "persistent":
		return ui.EffortPersistent
	}
	return ""
}

func effortNode(m *Model) (ui.Effort, bool) {
	if len(m.EffortOpts) == 0 && m.Effort == "" {
		return ui.Effort{}, false
	}
	label := variantTitle(m.Effort)
	for _, o := range m.EffortOpts {
		if o.Value == m.Effort {
			label = o.Label
			break
		}
	}
	levels := make([]ui.EffortLevel, 0, len(m.EffortOpts))
	for _, o := range m.EffortOpts {
		if lvl := effortLevel(o.Value); lvl != "" {
			levels = append(levels, lvl)
		}
	}
	return ui.Effort{
		Common: ui.Common{
			Key:   "omp.composer.effort",
			Title: "Thinking effort: " + label,
		},
		Level:  effortLevel(m.Effort),
		Levels: levels,
	}, true
}

func modeMenu(m *Model, h handlers) tern.Element {
	label := m.Mode
	for _, o := range m.ModeOpts {
		if o.Value == m.Mode {
			label = o.Label
			break
		}
	}
	items := make([]ui.MenuEntry, 0, len(m.ModeOpts))
	for _, o := range m.ModeOpts {
		items = append(items, ui.MenuItem{ID: o.Value, Label: o.Label, Radio: "mode", Checked: boolPtr(o.Value == m.Mode)})
	}
	return ui.Menu{
		Common: ui.Common{
			Key:   "omp.composer.mode",
			Role:  "topencode.composer.mode",
			Title: "Mode",
			Props: map[string]any{"composerPart": "extras"},
		},
		Text:    label,
		Caret:   true,
		Trigger: ui.ButtonQuiet,
		Variant: ui.MenuDense,
		Open:    h.modeOpen,
		Active:  h.modeActive,
		Items:   items,
	}
}

// completionState is the editor token a completion picker is for:
// kind "file" (@query) or "command" (/query), with the query's
// UTF-16 range in the draft for the picker's caret anchor.
type completionState struct {
	kind  string
	query string
	from  int // UTF-16 range of query in the draft
	to    int
	// Rune range of the query, for display splicing.
	fromRune int
	toRune   int
}

func (c completionState) dismissKey() string {
	return fmt.Sprintf("%s:%s:%d", c.kind, c.query, c.to)
}

func activeCompletion(m *Model) (completionState, bool) {
	runes := []rune(m.Draft)
	cursor := clamp(m.Cursor, 0, len(runes))
	if start, query, ok := atToken(m.Draft, cursor); ok {
		return completionState{kind: "file", query: query, from: utf16Offset(m.Draft, start+1), to: utf16Offset(m.Draft, cursor), fromRune: start + 1, toRune: cursor}, true
	}
	if strings.HasPrefix(m.Draft, "/") && !strings.ContainsAny(m.Draft, " \t\n") && cursor == len(runes) {
		return completionState{kind: "command", query: string(runes[1:]), from: utf16Offset(m.Draft, 1), to: utf16Offset(m.Draft, cursor), fromRune: 1, toRune: cursor}, true
	}
	return completionState{}, false
}

type completionItem struct {
	ID     string
	Label  string
	Detail string
}

func completionItems(m *Model, c completionState) []completionItem {
	if c.kind == "command" {
		hints := commandCompletions(m.Draft, m.Commands)
		out := make([]completionItem, 0, len(hints))
		for _, hint := range hints {
			out = append(out, completionItem{ID: hint.Name, Label: "/" + hint.Name, Detail: hint.Detail})
		}
		return out
	}
	its := atCompletionItems(c.query, m.Files, m.Skills)
	out := make([]completionItem, 0, len(its))
	for _, it := range its {
		out = append(out, completionItem{ID: it.Insert, Label: it.Text, Detail: it.Detail})
	}
	return out
}

func completionSelected(sel string, items []completionItem) string {
	for _, it := range items {
		if it.ID == sel {
			return sel
		}
	}
	if len(items) > 0 {
		return items[0].ID
	}
	return ""
}

func completionPickerItems(c completionState, its []completionItem) []ui.PickerItem {
	items := make([]ui.PickerItem, 0, len(its))
	for _, it := range its {
		items = append(items, ui.PickerItem{
			ID:     it.ID,
			Label:  ui.T(it.Label),
			Detail: ui.T(it.Detail),
			Hits:   queryHits(it.Label, c.query),
		})
	}
	return items
}

// completionPicker renders the inline Picker anchored at the
// editor caret: search bar take over the @// token, sheet at the
// caret line. Anchor/search/modal ride Props (no SDK fields yet).
// completionShown resolves the completion state the UI actually
// shows (active token, not dismissed, has items).
func completionShown(m *Model, h handlers) (completionState, []completionItem, bool) {
	c, ok := activeCompletion(m)
	if !ok || (h.compDismiss != "" && h.compDismiss == c.dismissKey()) {
		return completionState{}, nil, false
	}
	its := completionItems(m, c)
	if len(its) == 0 {
		return completionState{}, nil, false
	}
	return c, its, true
}

// editorDisplay is the text/cursor the editor node shows: while
// completion shows, the query range is spliced out (the pill
// carries it). The draft itself is untouched.
func editorDisplay(m *Model, h handlers) (string, int) {
	c, _, shown := completionShown(m, h)
	if !shown {
		return m.Draft, utf16Offset(m.Draft, m.Cursor)
	}
	runes := []rune(m.Draft)
	if c.fromRune < 0 || c.fromRune > len(runes) || c.toRune < c.fromRune || c.toRune > len(runes) {
		return m.Draft, utf16Offset(m.Draft, m.Cursor)
	}
	out := make([]rune, 0, len(runes)-(c.toRune-c.fromRune))
	out = append(out, runes[:c.fromRune]...)
	out = append(out, runes[c.toRune:]...)
	text := string(out)
	return text, utf16Offset(text, c.fromRune)
}

func completionPicker(m *Model, h handlers) tern.Element {
	c, its, shown := completionShown(m, h)
	if !shown {
		return nil
	}
	items := completionPickerItems(c, its)
	query := c.query
	noun := c.kind
	return ui.Picker{
		PickerCommon: ui.PickerCommon{
			Key:  "complete",
			Role: "topencode.complete.picker",
			OnSelect: func(ev *tern.Select) {
				if h.compSelect != nil {
					h.compSelect(ev.Item)
				}
			},
			OnActivate: func(ev *tern.Activate) {
				if c.kind == "command" {
					if h.pickCommand != nil {
						h.pickCommand(ev.Item)
					}
				} else if h.pickFile != nil {
					h.pickFile(ev.Item)
				}
			},
		},
		Size:     ui.SizeMD,
		Anchor:   ui.AtCaret(composerFocusID),
		Search:   ui.SearchBar,
		Modal:    boolPtr(false),
		Preview:  ui.PaneNone,
		Query:    &query,
		Noun:     noun,
		Selected: completionSelected(h.compSel, its),
		Items:    items,
		Empty:    ui.T("No matches"),
	}
}

// planChecklist renders one plan as a checklist in the given mode.
func planChecklist(key string, items []planItem, mode ui.ChecklistMode) ui.Checklist {
	todos := make([]ui.Todo, 0, len(items))
	for idx, it := range items {
		status := ui.TodoPending
		switch it.Status {
		case "completed":
			status = ui.TodoDone
		case "in_progress":
			status = ui.TodoActive
		case "cancelled":
			status = ui.TodoDropped
		}
		todos = append(todos, ui.Todo{
			ID:     fmt.Sprintf("i%d", idx),
			Text:   ui.T(it.Text),
			Status: status,
		})
	}
	return ui.Checklist{
		Common: ui.Common{Key: key},
		Phases: []ui.Phase{{Items: todos}},
		Mode:   mode,
	}
}

// queueNode renders prompts queued while a turn runs, as
// removable pills in the dock (chatPart "queue").
func queueNode(queue []queuedPrompt, h handlers) tern.Element {
	if len(queue) == 0 {
		return nil
	}
	pills := []tern.Element{}
	for i, p := range queue {
		ref := p.entryID
		label := truncateRunes(strings.Join(strings.Fields(p.text), " "), 48)
		pills = append(pills, ui.Button{
			Common: ui.Common{
				Key:   fmt.Sprintf("queue-%d", i),
				Title: "Queued — click to remove",
				OnClick: func(*tern.Action) {
					if h.dequeue != nil {
						h.dequeue(ref)
					}
				},
			},
			Text: label,
		})
	}
	return ui.Row{
		Common:   ui.Common{Key: "queue", Props: map[string]any{"chatPart": "queue"}},
		Wrap:     true,
		Gap:      ui.GapSM,
		Children: ui.Nodes(pills...),
	}
}

// planHUD returns the dock plan pill while any item is unfinished.
func planHUD(m *Model) tern.Element {
	for _, e := range m.Entries {
		if e.Kind != EntryPlan {
			continue
		}
		unfinished := false
		for _, it := range e.Plan {
			if it.Status != "completed" && it.Status != "cancelled" {
				unfinished = true
				break
			}
		}
		if unfinished {
			return planChecklist("plan-hud", e.Plan, ui.ChecklistHUD)
		}
		return nil
	}
	return nil
}

// contextMeter renders the context-window meter above the editor.
func contextMeter(m *Model) tern.Element {
	if m.ContextSize <= 0 || m.ContextUsed <= 0 {
		return nil
	}
	frac := float64(m.ContextUsed) / float64(m.ContextSize)
	if frac > 1 {
		frac = 1
	}
	warn, bad := 0.75, 0.9
	return ui.Meter{
		Common: ui.Common{
			Key:   "context",
			Role:  "omp.composer.context",
			Title: fmt.Sprintf("%s / %s tokens · /compact to free context", shortTokens(m.ContextUsed), shortTokens(m.ContextSize)),
			Props: map[string]any{"composerPart": "usage"},
		},
		Value:      &frac,
		Thresholds: &ui.Thresholds{Warn: &warn, Bad: &bad},
		Label:      ui.T(shortTokens(m.ContextUsed)),
		Total:      ui.T("/ " + shortTokens(m.ContextSize)),
	}
}

// modelButton is the bar's model+effort button; it opens the
// grouped model panel. Without a catalog it degrades to the
// placeholder badge.
func modelButton(m *Model, h handlers) []tern.Element {
	if len(m.ModelOpts) == 0 {
		badgeLabel := shortModelLabel(m)
		if badgeLabel == "" {
			badgeLabel = "model"
		}
		return []tern.Element{ui.Badge{
			Common: ui.Common{
				Key:   "omp.composer.model",
				Role:  "topencode.composer.model",
				Title: "Model and effort",
				Props: map[string]any{"composerPart": "model"},
				OnClick: func(*tern.Action) {
					if h.openModels != nil {
						h.openModels()
					}
				},
			},
			Text: badgeLabel,
		}}
	}
	label := shortModelLabel(m)
	children := []tern.Element{}
	if ef, ok := effortNode(m); ok {
		children = append(children, ef)
	}
	children = append(children, ui.Text{Common: ui.Common{Key: "model-label"}, Text: label, Truncate: ui.TruncateEnd})
	return []tern.Element{ui.Row{
		Common: ui.Common{
			Key:   "omp.composer.model",
			Role:  "topencode.composer.model",
			Title: "Model and effort",
			Props: map[string]any{"composerPart": "model"},
			OnClick: func(*tern.Action) {
				if h.openModels != nil {
					h.openModels()
				}
			},
		},
		Align:    ui.AlignCenter,
		Gap:      ui.GapSM,
		Children: ui.Nodes(children...),
	}}
}

// barNode renders the composer control bar: + menu, model and
// effort button, mode, then the send button pinned right. Usage
// lives only in the meter above the editor.
func barNode(m *Model, h handlers, sendable bool) tern.Element {
	children := []tern.Element{plusMenu(h)}
	children = append(children, modelButton(m, h)...)
	children = append(children, modeMenu(m, h))
	if menu := shellsMenu(m, h); menu != nil {
		children = append(children, menu)
	}
	children = append(children, ui.Text{Common: ui.Common{Key: "bar-spacer", Grow: 1}})
	children = append(children, ui.Spinner{Common: ui.Common{Role: "omp.composer.working", Hidden: !m.Working}})
	children = append(children, sendBarButton(m, sendable, h))
	return ui.Row{
		Common:   ui.Common{Key: "bar", Role: "omp.composer.bar", Props: map[string]any{"composerPart": "bar", "hostChips": []string{}}},
		Children: ui.Nodes(children...),
	}
}

func shortTokens(n int) string {
	switch {
	case n >= 1_000_000:
		s := strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1_000_000), ".0")
		return s + "M"
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func shortModelLabel(m *Model) string {
	for _, o := range m.ModelOpts {
		if o.Value == m.Model {
			return o.Label
		}
	}
	label := m.Model
	if i := strings.Index(label, "/"); i > 0 && !strings.Contains(label, " ") {
		label = label[i+1:]
	}
	return label
}

// actionValues merges an action's Values and its Value answer map.
func actionValues(ev *tern.Action) map[string]any {
	values := make(map[string]any, len(ev.Values))
	for k, v := range ev.Values {
		values[k] = v
	}
	if m, ok := ev.Value.(map[string]any); ok {
		for k, v := range m {
			values[k] = v
		}
	}
	return values
}

func questionsNode(q *questionView, h handlers) tern.Element {
	items := make([]ui.Question, 0, len(q.items))
	children := []tern.Element{}
	answers := make(map[string]any, len(q.answers))
	for k, v := range q.answers {
		answers[k] = v
	}
	for _, it := range q.items {
		item := ui.Question{ID: it.ID, Prompt: it.Prompt, Description: it.Description, Multi: it.Multi}
		for _, c := range it.Choices {
			item.Choices = append(item.Choices, ui.Choice{Value: c.Value, Label: c.Label, Detail: c.Detail})
		}
		if it.HasOther {
			item.Other = &ui.Other{Placeholder: "Another answer…"}
			children = append(children, ui.Input{
				Common: ui.Common{Key: it.ID + ".other"},
				Field:  ui.Field{Text: q.other[it.ID], Placeholder: ui.T("Another answer…")},
			})
			if txt := q.other[it.ID]; txt != "" {
				answers[it.ID] = txt
			}
		}
		items = append(items, item)
	}
	return ui.Questions{
		Common: ui.Common{
			Key: "questions",
			Max: &ui.Bounds{W: ui.Ch(110)},
			OnChange: func(ev *tern.Change) {
				item := ev.Item
				if item == "" {
					item = otherItemID(q.items, ev.ID)
				}
				if item != "" {
					h.change(item, ev.Value)
				}
			},
			OnAction: map[string]func(*tern.Action){
				"next":   func(ev *tern.Action) { h.act("next", ev.Item, actionValues(ev)) },
				"back":   func(ev *tern.Action) { h.act("back", ev.Item, actionValues(ev)) },
				"skip":   func(ev *tern.Action) { h.act("skip", ev.Item, actionValues(ev)) },
				"submit": func(ev *tern.Action) { h.act("submit", ev.Item, actionValues(ev)) },
			},
			OnSelect: func(ev *tern.Select) {
				h.selectQ(ev.Item)
			},
		},
		Items:    items,
		Step:     q.step,
		Answers:  answers,
		Submit:   "Send",
		Children: children,
	}
}

// resumePicker renders the session picker sheet in the layer.
func resumePicker(rv *resumeView, h handlers) tern.Element {
	filtered := filteredResumeItems(rv)
	items := make([]ui.PickerItem, 0, len(filtered))
	for _, it := range filtered {
		items = append(items, ui.PickerItem{
			ID:     it.ID,
			Label:  ui.T(it.Title),
			Detail: ui.T(it.Detail),
			Icon:   "history",
		})
	}
	query := rv.query
	total := len(rv.items)
	return ui.Picker{
		PickerCommon: ui.PickerCommon{
			Key:  "resume",
			Role: "topencode.resume.picker",
			OnSelect: func(ev *tern.Select) {
				h.resumeSelect(ev.Item)
			},
			OnActivate: func(ev *tern.Activate) {
				h.pickResume(ev.Item)
			},
		},
		Size:        ui.SizeMD,
		Preview:     ui.PaneNone,
		Title:       ui.T("Resume session"),
		Subtitle:    ui.T("sessions in this folder"),
		Icon:        "history",
		Query:       &query,
		Placeholder: "Filter sessions…",
		Noun:        "session",
		Selected:    effectiveResumeSelected(rv, filtered),
		Total:       &total,
		Items:       items,
		Empty:       ui.T("No sessions match"),
	}
}

// modelPanelDetail is one panel row's muted detail: the effort
// word plus the price word.
func modelPanelDetail(mv *modelPickerView, it modelOption) string {
	parts := []string{}
	if it.Value == mv.current && mv.currentEffort != "" {
		parts = append(parts, variantTitle(mv.currentEffort))
	} else if len(it.Efforts) > 0 {
		parts = append(parts, "Default")
	}
	if it.Free {
		parts = append(parts, "Free")
	} else if it.HasPrice {
		parts = append(parts, fmt.Sprintf("$%g/$%g", it.PriceIn, it.PriceOut))
	}
	return strings.Join(parts, " \u00b7 ")
}

// preferredSelected resolves the picker's Selected id. The first
// frame after opening selects the first row; the next frame the
// real selection, so the widget adopts it and scrolls to it (it
// honors Selected for scroll-on-open but only takes the selection
// bar on a post-mount change; harness-verified).
func preferredSelected(mv *modelPickerView, filtered []modelOption) string {
	if mv.selReady || len(filtered) == 0 {
		return effectiveModelSelected(mv, filtered)
	}
	if ord := displayOrder(mv, filtered); len(ord) > 0 {
		return ord[0]
	}
	return filtered[0].Value
}

// modelPickerPanel renders the model sheet in the layer: server-
// style picker with scope rail (providers), grouped rows
// (Favorites, Recent, providers), fact columns, current check,
// and a preview line under the list. Native widget selection and
// scrolling; no anchoring involved.
func modelPickerPanel(mv *modelPickerView, h handlers) tern.Element {
	filtered := filteredModels(mv)
	var items []ui.PickerItem
	var order []ui.OrderEntry
	row := func(it modelOption) {
		facts := map[string]any{}
		if it.Context > 0 {
			facts["ctx"] = ui.T(shortContext(it.Context))
		}
		if it.HasPrice {
			if it.Free {
				facts["price"] = ui.T("Free")
			} else {
				facts["price"] = ui.T(fmt.Sprintf("$%g/$%g", it.PriceIn, it.PriceOut))
			}
		}
		var badges []ui.Chip
		if it.Free {
			badges = append(badges, ui.Chip{Text: "Free", Tone: ui.ToneSuccess})
		}
		detail := ""
		if it.Value == mv.current && mv.currentEffort != "" {
			detail = variantTitle(mv.currentEffort)
		} else if len(it.Efforts) > 0 {
			detail = "Default"
		}
		items = append(items, ui.PickerItem{
			ID:     it.Value,
			Label:  ui.T(it.Label),
			Detail: ui.T(detail),
			Badges: badges,
			Facts:  facts,
			Hits:   queryHits(it.Label, mv.query),
			Mark:   &ui.Face{Icon: ui.IconName("provider:" + it.ProviderID), Seed: it.ProviderID, Text: it.Provider},
		})
		order = append(order, ui.OrderEntry{ID: it.Value})
	}
	section := func(title string, slots []modelOption) {
		if len(slots) == 0 {
			return
		}
		count := len(slots)
		order = append(order, ui.OrderEntry{Group: title, Label: ui.T(title), Count: &count})
		for _, it := range slots {
			row(it)
		}
	}
	for _, g := range modelDisplayGroups(mv, filtered) {
		section(g.Title, g.Items)
	}

	scope := mv.scope
	if scope == "" {
		scope = "all"
	}
	scopes := []ui.Scope{{ID: "all", Label: ui.T("All"), Mark: &ui.Face{Icon: ui.IconSparkle, Seed: "all", Text: "All"}}}
	providerOrder := []string{}
	providerName := map[string]string{}
	providerCount := map[string]int{}
	for _, it := range mv.items {
		if _, ok := providerCount[it.ProviderID]; !ok {
			providerOrder = append(providerOrder, it.ProviderID)
			providerName[it.ProviderID] = it.Provider
		}
		providerCount[it.ProviderID]++
	}
	for _, pid := range providerOrder {
		count := providerCount[pid]
		scopes = append(scopes, ui.Scope{
			ID:    pid,
			Group: providerName[pid],
			Label: ui.T(providerName[pid]),
			Mark:  &ui.Face{Icon: ui.IconName("provider:" + pid), Seed: pid, Text: providerName[pid]},
			Count: &count,
		})
	}

	query := mv.query
	total := len(mv.items)
	var current []string
	if mv.current != "" {
		current = []string{mv.current}
	}
	preferred := effectiveModelSelected(mv, filtered)
	previewLine := ui.Text{Common: ui.Common{Key: "model-preview-line"}}
	props := map[string]any{}
	if it := mv.item(preferred); it != nil {
		previewLine.Spans = []ui.Span{
			{T: it.Label, S: "strong"},
			{T: " \u00b7 " + it.Provider, S: "muted"},
		}
		if len(it.Efforts) > 0 {
			steps := make([]map[string]any, 0, len(it.Efforts))
			for _, e := range it.Efforts {
				steps = append(steps, map[string]any{"id": e, "label": variantTitle(e)})
			}
			value := mv.effort
			if value == "" {
				value = mv.defaultEffort(it)
			}
			props["level"] = map[string]any{
				"label": "Thinking",
				"steps": steps,
				"value": value,
				"keys":  []string{"left", "right"},
			}
		}
	}
	return ui.Picker{
		PickerCommon: ui.PickerCommon{
			Key:   "model-picker",
			Role:  "topencode.model.picker",
			Props: props,
			OnSelect: func(ev *tern.Select) {
				h.modelSelect(ev.Item)
			},
			OnActivate: func(ev *tern.Activate) {
				h.modelPick(ev.Item)
			},
		},
		Size:        ui.SizeMD,
		Anchor:      ui.AnchorComposer,
		Preview:     ui.PaneBelow,
		Title:       ui.T("Model"),
		Subtitle:    ui.T("\u2190 \u2192 thinking"),
		Icon:        ui.IconSparkle,
		Query:       &query,
		Placeholder: "Search models\u2026",
		Noun:        "model",
		Selected:    preferredSelected(mv, filtered),
		Current:     current,
		Total:       &total,
		Items:       items,
		Order:       order,
		Scopes:      scopes,
		Scope:       scope,
		Columns: []ui.PickerColumn{
			{ID: "ctx", Head: "Context"},
			{ID: "price", Head: "$/M"},
		},
		Empty: ui.T("No models match"),
		Children: ui.Nodes(
			previewLine,
			ui.Text{
				Common: ui.Common{Key: "model-panel-hints"},
				Spans:  []ui.Span{{T: "\u2191\u2193 navigate \u00b7 \u2190\u2192 thinking \u00b7 Ctrl+F favorite \u00b7 \u21b5 done", S: "dim"}},
				Wrap:   ui.WrapNone,
			},
		),
	}
}

// trayNode renders the dock tray of subagent cards, feature-gated.
func trayNode(cards []trayCard, m *Model, h handlers) tern.Element {
	mainState := "idle"
	if m.Working {
		mainState = "working"
	}
	children := make([]tern.Element, 0, len(cards))
	for _, c := range cards {
		ref := c.Ref
		children = append(children, ui.Col{
			Common: ui.Common{
				Key:  "tray-card-" + c.Ref,
				Role: "omp.tray.card",
				Props: map[string]any{
					"item":   "agent",
					"ref":    c.Ref,
					"status": c.Status,
					"look":   false,
				},
				OnAction: map[string]func(*tern.Action){
					"tray.open": func(*tern.Action) { h.trayOpen(ref) },
					"tray.peek": func(*tern.Action) { h.trayOpen(ref) },
					"tray.stop": func(*tern.Action) { h.trayStop(ref) },
				},
			},
			Children: ui.Nodes(
				ui.Row{
					Common: ui.Common{Role: "omp.tray.head"},
					Children: ui.Nodes(
						ui.Text{Common: ui.Common{Role: "omp.tray.name"}, Text: c.Name},
					),
				},
				ui.Text{Common: ui.Common{Role: "omp.tray.doing"}, Text: c.Line},
			),
		})
	}
	return ui.Col{
		Common: ui.Common{
			Key:    "tray",
			Role:   "omp.tray",
			Hidden: len(cards) == 0,
			Props: map[string]any{
				"main":  mainState,
				"quiet": trayQuiet(cards),
			},
			OnAction: map[string]func(*tern.Action){
				"tray.open": func(ev *tern.Action) { h.trayOpen(scopeValue(ev.Value)) },
				"tray.peek": func(ev *tern.Action) { h.trayOpen(scopeValue(ev.Value)) },
				"tray.stop": func(ev *tern.Action) { h.trayStop(scopeValue(ev.Value)) },
			},
		},
		Children: ui.Nodes(children...),
	}
}

func render(m *Model, q *questionView, rv *resumeView, mv *modelPickerView, sendable bool, h handlers, pending []stagedAttachment) tern.View {
	main := ui.Nodes(frozenTranscript(m, h)...)
	dock := []tern.Element{}
	var layer tern.Element
	switch {
	case q != nil:
		dock = append(dock, questionsNode(q, h))
	case rv != nil:
		layer = resumePicker(rv, h)
	case mv != nil:
		layer = modelPickerPanel(mv, h)
	default:
		layer = completionPicker(m, h)
	}
	if h.detail != nil {
		layer = h.detail
	}
	if h.trayOK {
		if cards := trayCards(m); len(cards) > 0 {
			dock = append(dock, trayNode(cards, m, h))
		}
	}
	if q == nil && rv == nil {
		if hud := planHUD(m); hud != nil {
			dock = append(dock, hud)
		}
	}
	if qn := queueNode(h.queue, h); qn != nil {
		dock = append(dock, qn)
	}
	dock = append(dock, composerNode(m, sendable, pending, h, q != nil, rv != nil || mv != nil))
	view := tern.View{Main: main, Dock: ui.Nodes(dock...)}
	if layer != nil {
		view.Layer = ui.Nodes(layer)
	}
	return view
}

// renderDraft is the keystroke frame path: when only the draft
// (and possibly the completion picker's query) changed, send raw
// ops for the editor (+picker) instead of a full reconciled
// Render, whose compile remarshals the whole transcript.
func (a *App) renderDraft() {
	if a.tryTypingOps() {
		return
	}
	a.render()
}

func (a *App) tryTypingOps() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.surface == nil || a.picker != nil || a.modelPicker != nil ||
		a.frontQuestionLocked() != nil || a.plusOpen || a.modeOpen || a.shellsOpen {
		return false
	}
	h := handlers{compDismiss: a.compDismiss, compSel: a.compSel}
	_, _, shown := completionShown(&a.model, h)
	if shown || a.compMounted {
		// Completion frames go through full renders: the
		// frontend editor corrupts under raw text ops while its
		// buffer holds optimistic token chars (D39/D40).
		return false
	}
	displayText, displayCursor := editorDisplay(&a.model, h)
	ops := []tern.Op{}
	if displayCursor != a.sentCursor16 {
		ops = append(ops, tern.OpSet(composerFocusID, map[string]any{"cursor": displayCursor}))
	}
	textOps := 0
	switch {
	case a.sentDraft != "" && strings.HasPrefix(displayText, a.sentDraft):
		if suffix := displayText[len(a.sentDraft):]; suffix != "" {
			ops = append(ops, tern.OpText(composerFocusID, "append", suffix))
			textOps++
		}
	case displayText != a.sentDraft:
		ops = append(ops, tern.OpText(composerFocusID, "replace", displayText))
		textOps++
	}
	if len(ops) == 0 {
		a.sentDraft = displayText
		a.sentCursor16 = displayCursor
		return true
	}
	if err := a.surface.Send(ops...); err != nil {
		return false
	}
	a.sentDraft = displayText
	a.sentCursor16 = displayCursor
	if textOps > 0 {
		a.fastDirty = true
	}
	return true
}

func usageNotice(res *acp.PromptResult) string {
	if res == nil || res.Usage == nil {
		return ""
	}
	u := res.Usage
	if u.TotalTokens == 0 {
		return ""
	}
	return fmt.Sprintf("turn done · %s in, %s out, %s cached",
		shortTokens(u.InputTokens), shortTokens(u.OutputTokens), shortTokens(u.CachedReadTokens))
}

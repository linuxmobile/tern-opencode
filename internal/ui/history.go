package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// maxPromptHistory caps one cwd's recall list.
const maxPromptHistory = 100

func promptHistoryPath(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "prompt-history.json")
}

// loadPromptHistory reads the per-cwd prompt history, oldest first.
func loadPromptHistory(dataDir string) map[string][]string {
	out := map[string][]string{}
	path := promptHistoryPath(dataDir)
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	if json.Unmarshal(raw, &out) != nil {
		return map[string][]string{}
	}
	for cwd, list := range out {
		if len(list) > maxPromptHistory {
			out[cwd] = list[len(list)-maxPromptHistory:]
		}
	}
	return out
}

// savePromptHistory writes the whole map atomically.
func savePromptHistory(dataDir string, all map[string][]string) {
	path := promptHistoryPath(dataDir)
	if path == "" {
		return
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// recordHistoryLocked appends a submitted prompt to this cwd's history.
// Caller holds mu.
func (a *App) recordHistoryLocked(text string) {
	text = strings.TrimSpace(text)
	if text == "" || a.cwd == "" {
		return
	}
	if a.historyAll == nil {
		a.historyAll = map[string][]string{}
	}
	list := a.historyAll[a.cwd]
	if n := len(list); n > 0 && list[n-1] == text {
		return
	}
	list = append(list, text)
	if len(list) > maxPromptHistory {
		list = list[len(list)-maxPromptHistory:]
	}
	a.historyAll[a.cwd] = list
	a.historyIdx = len(list)
	a.historyActive = false
	go a.persistHistory()
}

// persistHistory writes the history map off the caller's goroutine.
func (a *App) persistHistory() {
	a.mu.Lock()
	all := make(map[string][]string, len(a.historyAll))
	for cwd, list := range a.historyAll {
		all[cwd] = append([]string{}, list...)
	}
	dir := a.opts.DataDir
	a.mu.Unlock()
	savePromptHistory(dir, all)
}

// historyStep recalls an older (-1) or newer (1) prompt into the composer,
// restoring the draft that was being edited once the list runs out.
func (a *App) historyStep(dir int) {
	a.mu.Lock()
	list := a.historyAll[a.cwd]
	if len(list) == 0 {
		a.mu.Unlock()
		return
	}
	if !a.historyActive {
		if dir > 0 {
			a.mu.Unlock()
			return
		}
		a.historyActive = true
		a.historySaved = a.model.Draft
		a.historySavedCursor = a.model.Cursor
		a.historyIdx = len(list)
	}
	idx := a.historyIdx + dir
	switch {
	case idx >= len(list):
		a.historyActive = false
		a.historyIdx = len(list)
		a.model.SetDraft(a.historySaved)
		a.model.Cursor = a.historySavedCursor
	case idx < 0:
		a.historyIdx = 0
		a.model.SetDraft(list[0])
	default:
		a.historyIdx = idx
		a.model.SetDraft(list[idx])
	}
	a.mu.Unlock()
	a.renderDraft()
}

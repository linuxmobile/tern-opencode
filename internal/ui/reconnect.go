package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

// reconnectEntryID marks the connection-lost card.
const reconnectEntryID = "reconnect"

// retryNotice extracts an opencode/retry payload from update _meta.
func retryNotice(meta json.RawMessage) string {
	if len(meta) == 0 {
		return ""
	}
	var m struct {
		Retry struct {
			Message string `json:"message"`
			DelayMs int64  `json:"delayMs"`
		} `json:"opencode/retry"`
	}
	if json.Unmarshal(meta, &m) != nil {
		return ""
	}
	text := m.Retry.Message
	if text == "" && m.Retry.DelayMs == 0 {
		return ""
	}
	if m.Retry.DelayMs > 0 {
		if text != "" {
			text += " "
		}
		text += fmt.Sprintf("(retrying in %s)", (time.Duration(m.Retry.DelayMs) * time.Millisecond).Round(time.Second))
	}
	return text
}

// isCompactionKind reports whether an update kind announces compaction.
func isCompactionKind(kind string) bool {
	return strings.Contains(strings.ToLower(kind), "compact")
}

// compactionNotice renders a compaction notice with context state and any
// summary the update carried.
func compactionNotice(m *Model, kind, summary string) string {
	k := strings.ToLower(kind)
	if strings.Contains(k, "complete") || strings.Contains(k, "done") || strings.Contains(k, "end") {
		summary = strings.TrimSpace(summary)
		if summary != "" {
			if runes := []rune(summary); len(runes) > 600 {
				summary = string(runes[:600]) + "…"
			}
			return "Context compacted: " + summary
		}
		return "Context compacted."
	}
	if m != nil && m.ContextSize > 0 {
		return fmt.Sprintf("Compacting context… (was %d%% · %s)", m.ContextUsed*100/m.ContextSize, shortTokens(int64(m.ContextUsed)))
	}
	return "Compacting context…"
}

// showReconnectCard adds the connection-lost card once.
func (a *App) showReconnectCard(detail string) {
	a.mu.Lock()
	a.sendable = false
	for _, e := range a.model.Entries {
		if e.ID == reconnectEntryID {
			a.mu.Unlock()
			a.render()
			return
		}
	}
	text := "The OpenCode ACP process ended. Your session is saved — reconnect to continue."
	if detail != "" {
		text = detail
	}
	a.model.touchEntries()
	a.model.Entries = append(a.model.Entries, Entry{
		Kind:   EntryCommand,
		ID:     reconnectEntryID,
		Title:  "Connection lost",
		Text:   text,
		Button: "Reconnect",
	})
	a.mu.Unlock()
	a.render()
}

// removeReconnectCard drops the connection-lost card.
func (a *App) removeReconnectCard() {
	a.mu.Lock()
	kept := a.model.Entries[:0]
	for _, e := range a.model.Entries {
		if e.ID != reconnectEntryID {
			kept = append(kept, e)
		}
	}
	a.model.Entries = kept
	a.model.touchEntries()
	a.mu.Unlock()
}

// onClientClosed reacts to the ACP process going away.
func (a *App) onClientClosed(client *acp.Client) {
	a.mu.Lock()
	dead := a.appDead
	current := a.getClient() == client
	a.mu.Unlock()
	if dead || !current {
		return
	}
	debugf("client: closed")
	a.reportState("error", "", "ACP process ended")
	a.showReconnectCard("")
	a.cancelApprovals()
	a.cancelQuestions()
}

// reconnect restarts the ACP process and reattaches the session.
func (a *App) reconnect() {
	a.mu.Lock()
	if a.reconnecting {
		a.mu.Unlock()
		return
	}
	a.reconnecting = true
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			a.reconnecting = false
			a.mu.Unlock()
		}()
		if a.svcMode {
			debugf("reconnect: service snapshot resync")
			if sid := a.getSession(); sid != "" {
				a.loadSessionByID(sid)
			}
			a.notice("Reconnected.")
			a.reportComputed()
			a.render()
			return
		}
		debugf("reconnect: start")
		if old := a.getClient(); old != nil {
			_ = old.Close()
		}
		client, err := acp.Start(context.Background(), a.opts.OpencodeBin, a.opts.Version)
		if err != nil {
			a.notice("reconnect failed: " + err.Error())
			return
		}
		a.setClient(client)
		client.SetUpdateHandler(a.onUpdate)
		client.SetReverseHandler(a.onReverse)
		client.SetCloseHandler(func() { a.onClientClosed(client) })
		if debugFile != nil {
			client.Record(debugFile)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := client.Initialize(ctx); err != nil {
			_ = client.Close()
			a.notice("reconnect failed: " + err.Error())
			a.showReconnectCard("")
			return
		}
		select {
		case a.started <- client:
		default:
		}
		if sid := a.getSession(); sid != "" {
			opts, err := client.ResumeSession(ctx, sid, a.workDir(), nil)
			if err != nil {
				debugf("reconnect: resume error: %v", err)
				a.notice("reconnected, but resume failed: " + err.Error())
			} else {
				a.mu.Lock()
				a.applyConfig(opts)
				a.mu.Unlock()
			}
		}
		a.mu.Lock()
		a.sendable = true
		a.mu.Unlock()
		a.removeReconnectCard()
		a.notice("Reconnected.")
		a.reportComputed()
		a.render()
		debugf("reconnect: ready")
	}()
}

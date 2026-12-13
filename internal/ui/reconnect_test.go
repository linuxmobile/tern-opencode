package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

func TestReconnectCardShownOnce(t *testing.T) {
	app := testApp()
	app.sendable = true
	app.showReconnectCard("")
	app.showReconnectCard("")
	count := 0
	for _, e := range app.model.Entries {
		if e.ID == reconnectEntryID {
			count++
			if e.Button != "Reconnect" {
				t.Fatalf("card button = %q", e.Button)
			}
		}
	}
	if count != 1 {
		t.Fatalf("reconnect cards = %d", count)
	}
	if app.sendable {
		t.Fatal("sendable still true after disconnect")
	}
	app.removeReconnectCard()
	for _, e := range app.model.Entries {
		if e.ID == reconnectEntryID {
			t.Fatal("card not removed")
		}
	}
}

func TestRetryNotice(t *testing.T) {
	meta, _ := json.Marshal(map[string]any{"opencode/retry": map[string]any{"message": "rate limited", "delayMs": 2000}})
	app := testApp()
	upd := acp.Update{Body: acp.UpdateBody{Kind: "session_info_update", Meta: meta}}
	app.onUpdate(upd)
	app.onUpdate(upd)
	notices := 0
	for _, e := range app.model.Entries {
		if e.Kind == EntryNotice && strings.HasPrefix(e.Text, "Retrying:") {
			notices++
			if !strings.Contains(e.Text, "rate limited") {
				t.Fatalf("notice = %q", e.Text)
			}
		}
	}
	if notices != 1 {
		t.Fatalf("retry notices = %d, entries=%+v", notices, app.model.Entries)
	}
}

func TestCompactionNotice(t *testing.T) {
	app := testApp()
	app.onUpdate(acp.Update{Body: acp.UpdateBody{Kind: "compaction_start"}})
	app.onUpdate(acp.Update{Body: acp.UpdateBody{Kind: "compaction_complete"}})
	var texts []string
	for _, e := range app.model.Entries {
		if e.Kind == EntryNotice {
			texts = append(texts, e.Text)
		}
	}
	if len(texts) != 2 || texts[0] != "Compacting context…" || texts[1] != "Context compacted." {
		t.Fatalf("notices = %v", texts)
	}
}

func TestRetryNoticeText(t *testing.T) {
	meta, _ := json.Marshal(map[string]any{"opencode/retry": map[string]any{"delayMs": 500}})
	if got := retryNotice(meta); got != "(retrying in 1s)" && got != "(retrying in 500ms)" {
		// Duration rounding to seconds: 500ms rounds to 1s (Round halves away).
		t.Fatalf("retryNotice = %q", got)
	}
	if got := retryNotice(nil); got != "" {
		t.Fatalf("empty meta = %q", got)
	}
}

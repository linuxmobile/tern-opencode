package ui

import (
	"strings"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func pickerFixtureApp() *App {
	app := testApp()
	app.catalogModels = []catalogModel{
		{ProviderID: "openrouter", ID: "openai/gpt-x", Name: "GPT X", Enabled: true, Variants: []catalogVariant{{ID: "low"}, {ID: "high"}}, Cost: []catalogCost{{Input: 8, Output: 40}}, Limit: &catalogLimit{Context: 1_000_000}},
		{ProviderID: "opencode-go", ID: "muse-ember-1.1-free", Name: "Muse Ember 1.1 Free", Enabled: true, Cost: []catalogCost{{Input: 0, Output: 0}}, Limit: &catalogLimit{Context: 1_048_576}},
		{ProviderID: "opencode", ID: "muse-ember-1.1-free", Name: "Muse Ember 1.1 Free", Enabled: true, Cost: []catalogCost{{Input: 0, Output: 0}}, Limit: &catalogLimit{Context: 1_048_576}},
	}
	app.providerNames = map[string]string{"openrouter": "OpenRouter", "opencode-go": "OpenCode Go", "opencode": "OpenCode"}
	app.model.Model = "opencode-go/muse-ember-1.1-free"
	app.model.Mode = "build"
	return app
}

func TestBuildModelOptionsSeparatesProviders(t *testing.T) {
	items := pickerFixtureApp().buildModelOptions()
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.ProviderID] = true
	}
	for _, pid := range []string{"openrouter", "opencode-go", "opencode"} {
		if !seen[pid] {
			t.Fatalf("provider %s missing from %+v", pid, items)
		}
	}
	var gpt *modelOption
	for i := range items {
		if items[i].Value == "openrouter/openai/gpt-x" {
			gpt = &items[i]
		}
	}
	if gpt == nil || len(gpt.Efforts) != 3 || gpt.Efforts[2] != "default" {
		t.Fatalf("gpt efforts = %+v", gpt)
	}
}

func panelSuggestions(t *testing.T, mv *modelPickerView, h handlers) []ui.Suggestion {
	t.Helper()
	el := modelPanel(mv, h)
	ov, ok := el.(ui.Overlay)
	if !ok {
		t.Fatalf("panel = %T, want small anchored Overlay", el)
	}
	if ov.Anchor.IsZero() {
		t.Fatal("panel must anchor to the model button")
	}
	nodes := ov.Children
	if len(nodes) == 0 {
		t.Fatal("panel has no children")
	}
	sug, ok := nodes[0].(ui.Suggestions)
	if !ok {
		t.Fatalf("panel body = %T, want Suggestions", nodes[0])
	}
	return sug.Items
}

func TestModelPanelSectionsAndEffortChips(t *testing.T) {
	app := pickerFixtureApp()
	app.histFavorites = []string{"openrouter/openai/gpt-x"}
	app.histRecent = []string{"opencode-go/muse-ember-1.1-free", "openrouter/openai/gpt-x"}
	app.openModelPicker()
	if app.modelPicker == nil {
		t.Fatal("panel did not open")
	}
	h := handlers{modelSelect: app.modelSelect, modelPick: app.modelActivate, modelEffort: app.modelEffortPick}
	items := panelSuggestions(t, app.modelPicker, h)
	var sections []string
	for _, it := range items {
		if len(it.ID) > 8 && it.ID[:8] == "section:" {
			sections = append(sections, it.Text)
		}
	}
	want := []string{"Favorites", "Recent", "OpenCode", "OpenCode Go", "OpenRouter"}
	if strings.Join(sections, ",") != strings.Join(want, ",") {
		t.Fatalf("sections = %v, want Favorites, Recent, then providers separated", sections)
	}
	// Navigate to the OpenRouter model and cycle effort with arrows semantics.
	app.modelSelect("openrouter/openai/gpt-x")
	app.modelCycleEffort(1)
	if app.modelPicker.effort == "" {
		t.Fatal("effort cycle produced empty effort")
	}
	preview := modelEffortPreview(app.modelPicker, h)
	if len(preview) != 2 {
		t.Fatalf("preview = %v", preview)
	}
	chips := preview[1].(ui.Row)
	if len(chips.Children) == 0 {
		t.Fatal("no effort chips for a variant model")
	}
	if btn, ok := chips.Children[0].(ui.Button); !ok || btn.Props["composerPart"] != "effort" {
		t.Fatalf("effort chip marker = %+v", chips.Children[0])
	}
	// Filtering keeps provider matches together.
	app.mu.Lock()
	app.modelPicker.query = "openrouter"
	filtered := filteredModels(app.modelPicker)
	app.mu.Unlock()
	if len(filtered) != 1 || filtered[0].ProviderID != "openrouter" {
		t.Fatalf("filtered = %+v", filtered)
	}
}

func TestRecordRecentAndFavoritesPersist(t *testing.T) {
	app := pickerFixtureApp()
	app.opts.DataDir = t.TempDir()
	app.recordRecent("openrouter/openai/gpt-x")
	app.recordRecent("opencode/muse-ember-1.1-free")
	app.recordRecent("openrouter/openai/gpt-x")
	want := []string{"openrouter/openai/gpt-x", "opencode/muse-ember-1.1-free"}
	if strings.Join(app.histRecent, ",") != strings.Join(want, ",") {
		t.Fatalf("recent = %v, want deduped newest-first %v", app.histRecent, want)
	}
	app.toggleFavorite("opencode-go/muse-ember-1.1-free")
	app.toggleFavorite("opencode-go/muse-ember-1.1-free")

	other := testApp()
	other.opts.DataDir = app.opts.DataDir
	other.loadModelHistory()
	if strings.Join(other.histRecent, ",") != strings.Join(want, ",") {
		t.Fatalf("reloaded recent = %v", other.histRecent)
	}
	if len(other.histFavorites) != 0 {
		t.Fatalf("toggled-off favorite persisted: %v", other.histFavorites)
	}
}

func TestTabAutocompletesCommand(t *testing.T) {
	app := testApp()
	app.model.Commands = []string{"model", "mode", "new"}
	app.model.SetDraft("/mo")
	app.model.Cursor = len([]rune("/mo"))
	if err := app.onKey(tern.Key{Name: "tab"}); err != nil {
		t.Fatal(err)
	}
	if app.pendingModel == "" && !strings.Contains(app.model.Draft, "model") && app.model.Draft == "/mo" {
		t.Fatalf("tab did not autocomplete, draft = %q", app.model.Draft)
	}
	// Digits no longer pick completions: "1" is literal text now.
	app2 := testApp()
	app2.model.Commands = []string{"model", "mode"}
	app2.model.SetDraft("/mo")
	app2.model.Cursor = len([]rune("/mo"))
	_ = app2.onKey(tern.Key{Name: "1", Text: "1"})
	if app2.model.Draft != "/mo1" {
		t.Fatalf("digit draft = %q, want literal insertion", app2.model.Draft)
	}
}

func TestApplyModelEffortWithoutSessionQueues(t *testing.T) {
	app := pickerFixtureApp()
	app.modelPicker = &modelPickerView{current: app.model.Model}
	app.applyModelEffort("openrouter/openai/gpt-x", "high")
	if app.modelPicker != nil {
		t.Fatal("panel must close on apply")
	}
	if app.pendingModel != "openrouter/openai/gpt-x" || app.pendingEffort != "high" {
		t.Fatalf("pending = model %q effort %q", app.pendingModel, app.pendingEffort)
	}
	if app.model.Model != "openrouter/openai/gpt-x" || app.model.Effort != "high" {
		t.Fatalf("model fields = %q/%q", app.model.Model, app.model.Effort)
	}
	if len(app.histRecent) != 1 || app.histRecent[0] != "openrouter/openai/gpt-x" {
		t.Fatalf("recent after apply = %v", app.histRecent)
	}
}

func TestModelPanelLayerPrecedence(t *testing.T) {
	app := pickerFixtureApp()
	app.openModelPicker()
	h := handlers{openModels: app.openModelPicker}
	view := render(&app.model, nil, nil, app.modelPicker, true, h, nil)
	nodes, ok := view.Layer.(tern.Nodes)
	if !ok || len(nodes) == 0 {
		t.Fatalf("layer = %T", view.Layer)
	}
	if _, ok := nodes[0].(ui.Overlay); !ok {
		t.Fatalf("layer[0] = %T, want small anchored Overlay", nodes[0])
	}
}

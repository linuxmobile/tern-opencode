package ui

import (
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

func TestModelPickerNodeGroupsAndEffortChips(t *testing.T) {
	app := pickerFixtureApp()
	app.openModelPicker()
	if app.modelPicker == nil {
		t.Fatal("panel did not open")
	}
	h := handlers{modelSelect: app.modelSelect, modelPick: app.modelActivate, modelEffort: app.modelEffortPick}
	el := modelPickerNode(app.modelPicker, h)
	p, ok := el.(ui.Picker)
	if !ok {
		t.Fatalf("element = %T", el)
	}
	groups := 0
	for _, o := range p.Order {
		if o.Group != "" {
			groups++
		}
	}
	if groups != 3 {
		t.Fatalf("group headers = %d, want providers separated (%+v)", groups, p.Order)
	}
	if len(p.Current) != 1 || p.Current[0] != "opencode-go/muse-ember-1.1-free" {
		t.Fatalf("current = %v", p.Current)
	}
	// Navigate to the OpenRouter model and cycle effort in-panel.
	app.modelSelect("openrouter/openai/gpt-x")
	el = modelPickerNode(app.modelPicker, h)
	val, ok := el.(ui.Picker)
	if !ok || val.Preview != ui.PaneBelow {
		t.Fatalf("preview = %+v ok=%v", val.Preview, ok)
	}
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
	if _, ok := nodes[0].(ui.Picker); !ok {
		t.Fatalf("layer[0] = %T, want model Picker", nodes[0])
	}
}

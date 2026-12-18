package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/linuxmobile/tern-opencode/internal/server"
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

func TestModelDisplayGroupsMatchNavigation(t *testing.T) {
	mv := &modelPickerView{
		items: []modelOption{
			{Value: "p1/a", Label: "A", ProviderID: "p1", Provider: "Provider One"},
			{Value: "p1/b", Label: "B", ProviderID: "p1", Provider: "Provider One"},
			{Value: "p2/c", Label: "C", ProviderID: "p2", Provider: "Provider Two"},
		},
		favorites: []string{"p2/c"},
		recent:    []string{"p1/b", "p2/c"},
	}
	filtered := filteredModels(mv)
	groups := modelDisplayGroups(mv, filtered)
	var flat []string
	for _, g := range groups {
		for _, it := range g.Items {
			flat = append(flat, it.Value)
		}
	}
	want := []string{"p2/c", "p1/b", "p1/a"}
	if strings.Join(flat, ",") != strings.Join(want, ",") {
		t.Fatalf("groups flat = %v, want %v", flat, want)
	}
	if got := displayOrder(mv, filtered); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("displayOrder = %v, want %v", got, want)
	}
	if len(groups) != 3 || groups[0].Title != "Favorites" || groups[1].Title != "Recent" || groups[2].Title != "Provider One" {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestQueryHitsUTF16(t *testing.T) {
	hits := queryHits("Muse 😀 Ember", "ember muse")
	if len(hits) != 2 {
		t.Fatalf("hits = %v, want 2", hits)
	}
	// "Muse " = 5 units; "😀" is 2 units, measuring in UTF-16.
	if hits[0] != [2]int{8, 13} || hits[1] != [2]int{0, 4} {
		t.Fatalf("hits = %v", hits)
	}
	if hits := queryHits("GPT X", "zzz"); hits != nil {
		t.Fatalf("no-match hits = %v, want nil", hits)
	}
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
	if gpt == nil || len(gpt.Efforts) != 3 || gpt.Efforts[0] != "default" {
		t.Fatalf("gpt efforts = %+v", gpt)
	}
}

func panelPicker(t *testing.T, mv *modelPickerView, h handlers) ui.Picker {
	t.Helper()
	pk, ok := modelPickerPanel(mv, h).(ui.Picker)
	if !ok {
		t.Fatalf("panel = %T, want ui.Picker sheet", modelPickerPanel(mv, h))
	}
	return pk
}

func TestModelPanelSectionsAndEffortChips(t *testing.T) {
	app := pickerFixtureApp()
	app.histFavorites = []string{"openrouter/openai/gpt-x"}
	app.histRecent = []string{"opencode-go/muse-ember-1.1-free", "openrouter/openai/gpt-x"}
	app.openModelPicker()
	if app.modelPicker == nil {
		t.Fatal("panel did not open")
	}
	app.modelPicker.selReady = true
	h := handlers{modelSelect: app.modelSelect, modelPick: app.modelActivate}
	pk := panelPicker(t, app.modelPicker, h)
	var groups []string
	for _, o := range pk.Order {
		if o.Group != "" {
			groups = append(groups, o.Group)
		}
	}
	if len(groups) < 3 || groups[0] != "Favorites" || groups[1] != "Recent" {
		t.Fatalf("groups = %v, want Favorites, Recent first, providers after (deduped)", groups)
	}
	if len(pk.Scopes) != 4 {
		t.Fatalf("scopes = %d, want All + 3 providers", len(pk.Scopes))
	}
	if len(pk.Current) != 1 || pk.Current[0] != "opencode-go/muse-ember-1.1-free" {
		t.Fatalf("current = %v", pk.Current)
	}
	if pk.Selected != "opencode-go/muse-ember-1.1-free" {
		t.Fatalf("selected = %q, want current model initially", pk.Selected)
	}
	app.modelSelect("openrouter/openai/gpt-x")
	pk = panelPicker(t, app.modelPicker, h)
	if pk.Selected != "openrouter/openai/gpt-x" {
		t.Fatalf("selected after move = %q", pk.Selected)
	}
	// Scope rail filters to one provider.
	app.modelSelect("opencode-go")
	filtered := filteredModels(app.modelPicker)
	for _, it := range filtered {
		if it.ProviderID != "opencode-go" {
			t.Fatalf("scope leaked %q", it.Value)
		}
	}
	app.modelSelect("all")
	app.mu.Lock()
	app.modelPicker.query = "free go"
	filtered = filteredModels(app.modelPicker)
	app.mu.Unlock()
	if len(filtered) == 0 {
		t.Fatal("multi-word filter 'free go' matched nothing")
	}
	for _, it := range filtered {
		hay := strings.ToLower(it.Label + " " + it.Provider + " " + it.Value)
		if !strings.Contains(hay, "free") || !strings.Contains(hay, "go") {
			t.Fatalf("word filter kept %q without both words", it.Value)
		}
	}
}

func TestModelPanelClickPicksInOneClick(t *testing.T) {
	app := pickerFixtureApp()
	app.openModelPicker()
	if app.modelPicker == nil {
		t.Fatal("panel did not open")
	}
	app.modelPicker.selReady = true
	h := handlers{modelSelect: app.modelSelect, modelPick: app.modelActivate}
	pk := panelPicker(t, app.modelPicker, h)
	if pk.PickerCommon.OnSelect == nil {
		t.Fatal("panel has no OnSelect")
	}
	// A scope select only filters; the panel stays open.
	pk.PickerCommon.OnSelect(&tern.Select{Item: "openrouter"})
	app.mu.Lock()
	scope, open := app.modelPicker.scope, app.modelPicker != nil
	app.mu.Unlock()
	if !open || scope != "openrouter" {
		t.Fatalf("scope select: open=%v scope=%q, want filtered panel", open, scope)
	}
	app.modelSelect("all")
	pk = panelPicker(t, app.modelPicker, h)
	// One click on another model applies it and closes the panel.
	pk.PickerCommon.OnSelect(&tern.Select{Item: "openrouter/openai/gpt-x"})
	app.mu.Lock()
	model, pickerOpen := app.model.Model, app.modelPicker
	app.mu.Unlock()
	if pickerOpen != nil {
		t.Fatal("one click must close the panel")
	}
	if model != "openrouter/openai/gpt-x" {
		t.Fatalf("model after one click = %q, want picked model", model)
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
		t.Fatalf("layer[0] = %T, want model Picker sheet", nodes[0])
	}
}

func TestModelMoveWalksDisplayOrder(t *testing.T) {
	app := pickerFixtureApp()
	app.histFavorites = []string{"opencode-go/muse-ember-1.1-free"}
	app.histRecent = []string{"openrouter/openai/gpt-x"}
	app.openModelPicker()
	if app.modelPicker.selected != "opencode-go/muse-ember-1.1-free" {
		t.Fatalf("initial selected = %q", app.modelPicker.selected)
	}
	app.modelMove(1)
	if app.modelPicker.selected != "openrouter/openai/gpt-x" {
		t.Fatalf("down from favorite = %q, want next display row (Recent first)", app.modelPicker.selected)
	}
	app.modelMove(-1)
	if app.modelPicker.selected != "opencode-go/muse-ember-1.1-free" {
		t.Fatalf("up back = %q", app.modelPicker.selected)
	}
}

func TestEffortGlyphOpensModelPicker(t *testing.T) {
	app := pickerFixtureApp()
	app.model.EffortOpts = []configChoice{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}, {Value: "default", Label: "Default"}}
	app.model.Effort = "high"
	if err := app.handle(&tern.Action{ID: "dock.composer-col.bar.omp.composer.effort", Act: "click"}); err != nil {
		t.Fatal(err)
	}
	if app.modelPicker == nil {
		t.Fatal("effort glyph did not open the model picker")
	}
}

func TestModelPickerLevelStepsEffort(t *testing.T) {
	app := pickerFixtureApp()
	app.openModelPicker()
	app.modelSelect("openrouter/openai/gpt-x")
	app.setModelEffort("low")
	app.modelEffortMove(1)
	app.mu.Lock()
	mv := app.modelPicker
	effort := mv.effort
	app.mu.Unlock()
	if effort != "high" {
		t.Fatalf("effort = %q, want the next variant", effort)
	}
	pk := modelPickerPanel(mv, handlers{}).(ui.Picker)
	level, ok := pk.Props["level"].(map[string]any)
	if !ok || level["value"] != "high" {
		t.Fatalf("level prop = %v, want value high", pk.Props["level"])
	}
	if steps, ok := level["steps"].([]map[string]any); !ok || len(steps) != 3 {
		t.Fatalf("level steps = %v, want the model's variants plus default", level["steps"])
	} else if steps[0]["id"] != "default" {
		t.Fatalf("first step = %v, want default at the bottom of the ladder", steps[0])
	}
	app.modelActivate("")
	app.mu.Lock()
	pending := app.pendingEffort
	app.mu.Unlock()
	if pending != "high" {
		t.Fatalf("pending effort = %q, want the level picked in the panel", pending)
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

func TestModelPickRefreshesContextSize(t *testing.T) {
	app := pickerFixtureApp()
	app.model.ContextSize = 4_194_304
	app.model.ContextUsed = 1_500_000
	app.modelPicker = &modelPickerView{current: app.model.Model}
	app.applyModelEffort("openrouter/openai/gpt-x", "high")
	if app.model.Model != "openrouter/openai/gpt-x" {
		t.Fatalf("model = %q", app.model.Model)
	}
	if app.model.ContextSize != 1_000_000 || app.model.ContextUsed != 1_000_000 {
		t.Fatalf("context = used %d size %d, want 1000000 clamped", app.model.ContextUsed, app.model.ContextSize)
	}
}

func TestModelEffortSurvivesRowSelection(t *testing.T) {
	mv := &modelPickerView{
		items: []modelOption{
			{Value: "p/a", Efforts: []string{"default", "low", "high"}},
			{Value: "p/b", Efforts: []string{"default", "high"}},
			{Value: "p/c", Efforts: []string{"default", "low"}},
		},
		selected: "p/a",
		effort:   "high",
	}
	if got := mv.defaultEffort(mv.item("p/b")); got != "high" {
		t.Fatalf("effort on a model that offers it = %q, want high", got)
	}
	if got := mv.defaultEffort(mv.item("p/c")); got != "default" {
		t.Fatalf("effort on a model without it = %q, want default", got)
	}
}

func TestLevelClickAppliesEffortToCurrentModel(t *testing.T) {
	done := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{}}`)
		select {
		case done <- r.Method + " " + r.URL.Path + " " + string(body):
		default:
		}
	}))
	defer srv.Close()

	app := pickerFixtureApp()
	app.model.Model = "openrouter/openai/gpt-x"
	app.svcMode = true
	app.svc = &server.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.openModelPicker()
	app.setModelEffort("high")

	select {
	case got := <-done:
		if !strings.Contains(got, "POST /api/session/ses_1/model") || !strings.Contains(got, `"variant":"high"`) {
			t.Fatalf("effort request = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("effort request never arrived")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		app.mu.Lock()
		effort, open := app.model.Effort, app.modelPicker != nil
		app.mu.Unlock()
		if effort == "high" || time.Now().After(deadline) {
			if effort != "high" {
				t.Fatalf("composer effort = %q, want high", effort)
			}
			if !open {
				t.Fatal("applying a level must keep the panel open")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

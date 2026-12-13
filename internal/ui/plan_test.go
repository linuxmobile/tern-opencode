package ui

import (
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestSetPlanReplacesInPlace(t *testing.T) {
	m := &Model{}
	m.AddUser("go", nil)
	m.SetPlan([]planItem{{Text: "first", Status: "pending"}})
	m.SetPlan([]planItem{{Text: "first", Status: "completed"}, {Text: "second", Status: "in_progress"}})
	plans := 0
	for _, e := range m.Entries {
		if e.Kind == EntryPlan {
			plans++
			if len(e.Plan) != 2 || e.Plan[0].Status != "completed" {
				t.Fatalf("plan = %+v", e.Plan)
			}
		}
	}
	if plans != 1 || len(m.Entries) != 2 {
		t.Fatalf("plans=%d entries=%d", plans, len(m.Entries))
	}
}

func TestPlanChecklistNode(t *testing.T) {
	e := Entry{Kind: EntryPlan, Plan: []planItem{
		{Text: "one", Status: "completed"},
		{Text: "two", Status: "in_progress"},
		{Text: "three", Status: "pending"},
	}}
	node := entryNode(0, e, handlers{})
	list, ok := node.(ui.Checklist)
	if !ok {
		t.Fatalf("plan node = %T", node)
	}
	if list.Mode != ui.ChecklistFull || len(list.Phases) != 1 || len(list.Phases[0].Items) != 3 {
		t.Fatalf("checklist = %+v", list)
	}
	want := []ui.TodoState{ui.TodoDone, ui.TodoActive, ui.TodoPending}
	for i, w := range want {
		if got := list.Phases[0].Items[i]; got.Status != w || got.ID == "" {
			t.Fatalf("todo %d = %+v want status %s", i, got, w)
		}
	}
}

func TestPlanHUDVisibility(t *testing.T) {
	h := handlers{}
	m := &Model{Dir: "/tmp/ws"}
	m.SetPlan([]planItem{{Text: "one", Status: "in_progress"}})
	view := render(m, nil, nil, true, h, nil)
	found := false
	for _, child := range view.Dock.(tern.Nodes) {
		if cl, ok := child.(ui.Checklist); ok && cl.Mode == ui.ChecklistHUD {
			found = true
		}
	}
	if !found {
		t.Fatal("HUD missing while plan unfinished")
	}
	m.SetPlan([]planItem{{Text: "one", Status: "completed"}})
	view = render(m, nil, nil, true, h, nil)
	for _, child := range view.Dock.(tern.Nodes) {
		if cl, ok := child.(ui.Checklist); ok && cl.Mode == ui.ChecklistHUD {
			t.Fatal("HUD shown with finished plan")
		}
	}
}

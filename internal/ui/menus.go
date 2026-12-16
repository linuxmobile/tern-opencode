package ui

// anyMenuOpen reports whether a bar menu (plus/mode/shells) is open.
func (a *App) anyMenuOpen() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.plusOpen || a.modeOpen || a.shellsOpen
}

func (a *App) activeMenuKindLocked() string {
	switch {
	case a.shellsOpen:
		return "shells"
	case a.modeOpen:
		return "mode"
	case a.plusOpen:
		return "plus"
	}
	return ""
}

func (a *App) menuItemIDsLocked(kind string) []string {
	switch kind {
	case "shells":
		running := a.model.runningShells()
		ids := make([]string, 0, len(running))
		for _, sh := range running {
			ids = append(ids, sh.ID)
		}
		return ids
	case "mode":
		ids := make([]string, 0, len(a.model.ModeOpts))
		for _, o := range a.model.ModeOpts {
			ids = append(ids, o.Value)
		}
		return ids
	case "plus":
		return []string{"attach", "commands", "context", "shell"}
	}
	return nil
}

func (a *App) menuActiveLocked(kind string) string {
	switch kind {
	case "shells":
		return a.shellsActive
	case "mode":
		return a.modeActive
	case "plus":
		return a.plusActive
	}
	return ""
}

func (a *App) setMenuActiveLocked(kind, id string) {
	switch kind {
	case "shells":
		a.shellsActive = id
	case "mode":
		a.modeActive = id
	case "plus":
		a.plusActive = id
	}
}

// menuMove shifts the keyboard cursor of the open bar menu.
func (a *App) menuMove(delta int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	kind := a.activeMenuKindLocked()
	ids := a.menuItemIDsLocked(kind)
	if len(ids) == 0 {
		return
	}
	active := a.menuActiveLocked(kind)
	idx := 0
	for i, id := range ids {
		if id == active {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(ids) + len(ids)) % len(ids)
	a.setMenuActiveLocked(kind, ids[idx])
	a.render()
}

// menuActivate runs the open menu's highlighted row.
func (a *App) menuActivate() {
	a.mu.Lock()
	kind := a.activeMenuKindLocked()
	id := a.menuActiveLocked(kind)
	a.modeOpen, a.plusOpen, a.shellsOpen = false, false, false
	a.mu.Unlock()
	a.render()
	switch kind {
	case "mode":
		if id != "" {
			a.setModeArg(id)
		}
	case "plus":
		if id != "" {
			a.plusAction(id)
		}
	case "shells":
		if id != "" {
			a.openShellDetail(id)
		}
	}
}

func (a *App) closeMenus() {
	a.mu.Lock()
	changed := a.modeOpen || a.plusOpen || a.shellsOpen
	a.modeOpen, a.plusOpen, a.shellsOpen = false, false, false
	a.mu.Unlock()
	if changed {
		a.render()
	}
}

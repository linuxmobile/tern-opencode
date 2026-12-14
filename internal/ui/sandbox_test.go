package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func sandboxApp(root string) *App {
	return &App{opts: Options{SandboxRoots: func() []string { return []string{root} }}}
}

func TestAllowedRejectsSymlinkedParent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	a := sandboxApp(root)
	if !a.allowed(filepath.Join(root, "plain", "new.txt")) {
		t.Fatal("path under the root must be allowed")
	}
	if a.allowed(filepath.Join(root, "link", "new.txt")) {
		t.Fatal("write through a symlinked parent escaped the root")
	}
	if a.allowed(filepath.Join(root, "link")) {
		t.Fatal("the symlink itself resolves outside, so it must be denied")
	}
	if err := os.WriteFile(filepath.Join(outside, "real.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if a.allowed(filepath.Join(root, "link", "real.txt")) {
		t.Fatal("existing file behind a symlinked parent escaped the root")
	}
}

func TestAllowedAcceptsResolvedInside(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sub, filepath.Join(root, "alias")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	a := sandboxApp(root)
	if !a.allowed(filepath.Join(root, "alias", "f.txt")) {
		t.Fatal("symlink resolving inside the root must be allowed")
	}
}

func TestAllowedIncludesLiveCwd(t *testing.T) {
	root := t.TempDir()
	next := t.TempDir()
	a := sandboxApp(root)
	a.cwd = next
	path := filepath.Join(next, "f.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.allowed(path) {
		t.Fatal("the pane's current directory must be a sandbox root")
	}
}

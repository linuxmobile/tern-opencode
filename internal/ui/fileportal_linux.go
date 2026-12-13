//go:build linux

package ui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"path/filepath"

	"github.com/godbus/dbus/v5"
)

// pickFilesPortal asks the xdg-desktop-portal FileChooser for files.
// handled is false when the portal is unavailable, so callers fall
// back to zenity/kdialog; a shown dialog always reports handled.
func pickFilesPortal(ctx context.Context, cwd string) (paths []string, notice string, handled bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		debugf("portal: connect: %v", err)
		return nil, "", false
	}
	defer conn.Close()

	tokenBytes := make([]byte, 8)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, "", false
	}
	token := "topencode" + hex.EncodeToString(tokenBytes)

	sigCh := make(chan *dbus.Signal, 8)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)
	_ = conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
	)

	obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	options := map[string]dbus.Variant{
		"handle_token":   dbus.MakeVariant(token),
		"multiple":       dbus.MakeVariant(true),
		"current_folder": dbus.MakeVariant([]byte(filepath.Join(cwd, "/"))),
	}
	call := obj.Call("org.freedesktop.portal.FileChooser.OpenFile", 0, "", "Attach files", options)
	if call.Err != nil {
		debugf("portal: OpenFile: %v", call.Err)
		return nil, "", false
	}
	if len(call.Body) != 1 {
		return nil, "", false
	}
	handlePath, ok := call.Body[0].(dbus.ObjectPath)
	if !ok {
		return nil, "", false
	}
	debugf("portal: dialog open")

	for {
		select {
		case <-ctx.Done():
			return nil, "", true
		case sig := <-sigCh:
			if sig.Path != handlePath {
				continue
			}
			if len(sig.Body) < 2 {
				continue
			}
			code, _ := sig.Body[0].(uint32)
			if code == 1 {
				debugf("portal: cancelled")
				return nil, "", true
			}
			if code != 0 {
				debugf("portal: response %d", code)
				return nil, "", false
			}
			results, _ := sig.Body[1].(map[string]dbus.Variant)
			urisVar, ok := results["uris"]
			if !ok {
				return nil, "", true
			}
			uris, _ := urisVar.Value().([]string)
			for _, u := range uris {
				if p, err := fileURIToPath(u); err == nil {
					paths = append(paths, p)
				}
			}
			debugf("portal: picked %d", len(paths))
			return paths, "", true
		}
	}
}

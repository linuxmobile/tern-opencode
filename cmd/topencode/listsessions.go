package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

// listedSession is one --list-sessions output row.
type listedSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updatedAt"`
	CWD       string `json:"cwd"`
	Child     bool   `json:"child"`
}

// listSessionsCWD extracts the directory argument of --list-sessions.
func listSessionsCWD(args []string) (string, bool) {
	for i, a := range args {
		if a == "--list-sessions" {
			if i+1 < len(args) && len(args[i+1]) > 0 && args[i+1][0] != '-' {
				return args[i+1], true
			}
			return ".", true
		}
		if len(a) > len("--list-sessions=") && a[:len("--list-sessions=")] == "--list-sessions=" {
			return a[len("--list-sessions="):], true
		}
	}
	return "", false
}

// runListSessions prints the cwd's sessions as JSON for the Carly exports.
func runListSessions(args []string) int {
	dir, _ := listSessionsCWD(args)
	cwd, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "topencode: ", err)
		return 1
	}
	real, err := findRealOpencode()
	if err != nil {
		fmt.Fprintln(os.Stderr, "topencode:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := acp.Start(ctx, real, version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "topencode:", err)
		return 1
	}
	defer client.Close()
	if _, err := client.Initialize(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "topencode:", err)
		return 1
	}
	sessions, _, err := client.ListSessions(ctx, cwd, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "topencode:", err)
		return 1
	}
	out := make([]listedSession, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, listedSession{
			ID:        s.ID,
			Title:     s.Title,
			UpdatedAt: s.UpdatedAt,
			CWD:       s.CWD,
			Child:     s.Child() != nil,
		})
	}
	data, err := json.Marshal(out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "topencode:", err)
		return 1
	}
	fmt.Println(string(data))
	return 0
}

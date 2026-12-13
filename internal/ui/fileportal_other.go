//go:build !linux

package ui

import "context"

func pickFilesPortal(ctx context.Context, cwd string) (paths []string, notice string, handled bool) {
	return nil, "", false
}

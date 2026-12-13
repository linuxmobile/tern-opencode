//go:build !unix

package server

func pidAlive(pid int) bool {
	return pid > 0
}

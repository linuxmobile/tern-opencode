package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

var version = "dev"

const usageText = "topencode — OpenCode chat, native in Tern\n" +
	"\n" +
	"usage: topencode [--plain] [opencode flags] [dir]\n" +
	"\n" +
	"  Runs the native surface inside Tern; everywhere else it execs opencode.\n" +
	"  --plain        run the stock OpenCode TUI\n" +
	"  --session/-s   resume a session id\n" +
	"  --continue/-c  continue the last session here\n" +
	"  --model/-m     provider/model (see: opencode models)\n" +
	"  --agent        primary agent (mode)\n" +
	"  --prompt/-p    initial prompt\n" +
	"  --auto         auto-approve permissions\n" +
	"\n" +
	"  Everything else (opencode run, auth, serve, …) passes through untouched.\n"

var errNativeUnavailable = errors.New("native surface not built yet")

// runNative starts the TSP chat surface. Until it is wired, the caller
// falls back to exec'ing the stock CLI.
func runNative(args []string) error {
	return errNativeUnavailable
}

func inTernEnv() bool {
	if strings.EqualFold(os.Getenv("TERM_PROGRAM"), "tern") {
		return true
	}
	for _, key := range []string{"TERN_PANE", "TERN_WINDOW_PANE", "TERN_WINDOW_SOCKET", "TERN_EXE", "TMUX"} {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return false
}

func sameExecutable(a, b string) bool {
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	if errA == nil && errB == nil && os.SameFile(ai, bi) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func findRealOpencode() (string, error) {
	if override := os.Getenv("TOPENCODE_OPENCODE_BIN"); override != "" {
		return override, nil
	}
	self, _ := os.Executable()
	home, _ := os.UserHomeDir()
	dirs := []string{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.IsAbs(dir) {
			dirs = append(dirs, dir)
		}
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".opencode", "bin"),
			filepath.Join(home, ".cargo", "bin"),
		)
	}
	dirs = append(dirs, "/usr/local/bin", "/usr/bin", "/opt/homebrew/bin")
	for _, dir := range dirs {
		candidate := filepath.Join(dir, "opencode")
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		if self != "" && sameExecutable(self, candidate) {
			continue
		}
		return candidate, nil
	}
	return "", errors.New("opencode not found on PATH")
}

func execStock(args []string) error {
	real, err := findRealOpencode()
	if err != nil {
		return err
	}
	return execReplace(real, args)
}

func main() {
	argv0 := filepath.Base(os.Args[0])
	env := environment{
		argv0:       argv0,
		interactive: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
		inTern:      inTernEnv(),
		ternTSP:     os.Getenv("TERN_TSP"),
		nativeEnv:   os.Getenv("TOPENCODE_NATIVE"),
	}
	d := decide(env, os.Args[1:])

	switch d.kind {
	case decideLocalHelp:
		fmt.Print(usageText)
		return
	case decideLocalVersion:
		fmt.Println("topencode " + version)
		return
	case decideNative:
		if err := runNative(d.args); err != nil && !errors.Is(err, errNativeUnavailable) {
			fmt.Fprintln(os.Stderr, "topencode:", err)
			os.Exit(1)
		}
		if err := execStock(d.args); err != nil {
			fmt.Fprintln(os.Stderr, "topencode:", err)
			os.Exit(1)
		}
	default:
		if err := execStock(d.args); err != nil {
			fmt.Fprintln(os.Stderr, "topencode:", err)
			os.Exit(1)
		}
	}
}

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linuxmobile/tern-opencode/internal/ui"
	"github.com/stencil-hq/tern-sdk/go/tern"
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

// runNative starts the TSP chat surface. Outside a working TSP session it
// reports errNativeUnavailable and the caller execs the stock CLI.
func runNative(args []string, openResume bool) error {
	cwd, _ := os.Getwd()
	launch := ui.Launch{
		CWD:        cwd,
		Auto:       hasFlag(args, "--auto"),
		Continue:   hasFlag(args, "--continue") || hasFlag(args, "-c"),
		OpenResume: openResume,
	}
	if id, ok := flagValue(args, "--session", "-s"); ok {
		launch.Session = id
		launch.Continue = false
	}
	if dir, ok := trailingDir(args); ok {
		launch.CWD = dir
	}
	real, err := findRealOpencode()
	if err != nil {
		return err
	}
	sess, err := tern.Connect(context.Background(), tern.Options{
		App:      "topencode",
		Version:  version,
		Features: []string{tern.FeatureEdit, tern.FeatureUndo, tern.FeatureSend},
	})
	if err != nil {
		if errors.Is(err, tern.ErrUnsupported) {
			return errNativeUnavailable
		}
		return err
	}
	defer sess.Close()
	opts := ui.Options{
		Version:     version,
		OpencodeBin: real,
		Launch:      launch,
		DataDir:     os.Getenv("TOPENCODE_DATA_DIR"),
		SandboxRoots: func() []string {
			return []string{launch.CWD}
		},
	}
	if err := ui.Run(context.Background(), sess, opts); err != nil && !errors.Is(err, tern.ErrStop) {
		return err
	}
	return nil
}

// flagValue returns the value of the first of flags present, as `flag value`
// or `flag=value`.
func flagValue(args []string, flags ...string) (string, bool) {
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			return "", false
		}
		for _, flag := range flags {
			if tok == flag && i+1 < len(args) {
				return args[i+1], true
			}
			if strings.HasPrefix(tok, flag+"=") {
				return strings.TrimPrefix(tok, flag+"="), true
			}
		}
	}
	return "", false
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == flag {
			return true
		}
	}
	return false
}

// trailingDir reports the positional directory argument, if it is one.
func trailingDir(args []string) (string, bool) {
	pos, _ := firstPositional(args)
	if pos == "" {
		return "", false
	}
	info, err := os.Stat(pos)
	if err != nil || !info.IsDir() {
		return "", false
	}
	abs, err := filepath.Abs(pos)
	if err != nil {
		return "", false
	}
	return abs, true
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
	if argv0 != "opencode" && argv0 != "opencode.exe" {
		if _, ok := listSessionsCWD(os.Args[1:]); ok {
			os.Exit(runListSessions(os.Args[1:]))
		}
	}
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
		err := runNative(d.args, d.openResume)
		if err == nil {
			return
		}
		if !errors.Is(err, errNativeUnavailable) {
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

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func shimEnv() environment {
	return environment{argv0: "opencode", interactive: true, inTern: true}
}

func TestDecide(t *testing.T) {
	cases := []struct {
		name string
		env  environment
		args []string
		kind decisionKind
		want []string
	}{
		{"bare shim in Tern", shimEnv(), nil, decideNative, []string{}},
		{"dir positional", shimEnv(), []string{"/some/dir"}, decideNative, []string{"/some/dir"}},
		{"continue flag", shimEnv(), []string{"-c"}, decideNative, []string{"-c"}},
		{"session flag consumes value", shimEnv(), []string{"-s", "ses_1"}, decideNative, []string{"-s", "ses_1"}},
		{"model flag consumes value", shimEnv(), []string{"-m", "prov/model"}, decideNative, []string{"-m", "prov/model"}},
		{"prompt flag consumes value", shimEnv(), []string{"--prompt", "hi there"}, decideNative, []string{"--prompt", "hi there"}},
		{"auto flag", shimEnv(), []string{"--auto"}, decideNative, []string{"--auto"}},
		{"plain strips to stock", shimEnv(), []string{"--plain"}, decidePassthrough, []string{}},
		{"run subcommand", shimEnv(), []string{"run", "hi"}, decidePassthrough, []string{"run", "hi"}},
		{"acp subcommand", shimEnv(), []string{"acp"}, decidePassthrough, []string{"acp"}},
		{"auth subcommand", shimEnv(), []string{"auth", "login"}, decidePassthrough, []string{"auth", "login"}},
		{"models subcommand", shimEnv(), []string{"models"}, decidePassthrough, []string{"models"}},
		{"serve subcommand", shimEnv(), []string{"serve"}, decidePassthrough, []string{"serve"}},
		{"help flag as shim", shimEnv(), []string{"-h"}, decidePassthrough, []string{"-h"}},
		{"version flag as shim", shimEnv(), []string{"--version"}, decidePassthrough, []string{"--version"}},
		{"server flag", shimEnv(), []string{"--server", "http://x"}, decidePassthrough, []string{"--server", "http://x"}},
		{"completions flag", shimEnv(), []string{"--completions", "bash"}, decidePassthrough, []string{"--completions", "bash"}},
		{"standalone flag", shimEnv(), []string{"--standalone"}, decidePassthrough, []string{"--standalone"}},
		{"port flag", shimEnv(), []string{"--port", "4096"}, decidePassthrough, []string{"--port", "4096"}},
		{"dashdash stops scan", shimEnv(), []string{"--", "run"}, decideNative, []string{"--", "run"}},
		{"value flag then subcommand word", shimEnv(), []string{"-m", "prov/model", "run"}, decidePassthrough, []string{"-m", "prov/model", "run"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := decide(tc.env, tc.args)
			if got.kind != tc.kind {
				t.Fatalf("kind = %v, want %v", got.kind, tc.kind)
			}
			if !reflect.DeepEqual(got.args, tc.want) {
				t.Fatalf("args = %v, want %v", got.args, tc.want)
			}
		})
	}

	t.Run("topencode help is local", func(t *testing.T) {
		env := shimEnv()
		env.argv0 = "topencode"
		if got := decide(env, []string{"--help"}); got.kind != decideLocalHelp {
			t.Fatalf("kind = %v, want localHelp", got.kind)
		}
	})
	t.Run("topencode version is local", func(t *testing.T) {
		env := shimEnv()
		env.argv0 = "topencode"
		if got := decide(env, []string{"-v"}); got.kind != decideLocalVersion {
			t.Fatalf("kind = %v, want localVersion", got.kind)
		}
	})
	t.Run("TERN_TSP=0 passes through", func(t *testing.T) {
		env := shimEnv()
		env.ternTSP = "0"
		if got := decide(env, nil); got.kind != decidePassthrough {
			t.Fatalf("kind = %v, want passthrough", got.kind)
		}
	})
	t.Run("TOPENCODE_NATIVE=0 passes through", func(t *testing.T) {
		env := shimEnv()
		env.nativeEnv = "0"
		if got := decide(env, nil); got.kind != decidePassthrough {
			t.Fatalf("kind = %v, want passthrough", got.kind)
		}
	})
	t.Run("non-interactive passes through", func(t *testing.T) {
		env := shimEnv()
		env.interactive = false
		if got := decide(env, nil); got.kind != decidePassthrough {
			t.Fatalf("kind = %v, want passthrough", got.kind)
		}
	})
	t.Run("outside Tern passes through", func(t *testing.T) {
		env := shimEnv()
		env.inTern = false
		if got := decide(env, nil); got.kind != decidePassthrough {
			t.Fatalf("kind = %v, want passthrough", got.kind)
		}
	})
	t.Run("agent-block forces native outside Tern marks", func(t *testing.T) {
		env := shimEnv()
		env.inTern = false
		got := decide(env, []string{"--agent-block", "-c"})
		if got.kind != decideNative {
			t.Fatalf("kind = %v, want native", got.kind)
		}
		if !reflect.DeepEqual(got.args, []string{"-c"}) {
			t.Fatalf("args = %v, want [-c]", got.args)
		}
	})
}

func TestFlagValue(t *testing.T) {
	cases := []struct {
		args  []string
		want  string
		found bool
	}{
		{[]string{"-s", "ses_1"}, "ses_1", true},
		{[]string{"--session=ses_2"}, "ses_2", true},
		{[]string{"--session", "ses_3", "dir"}, "ses_3", true},
		{[]string{"-m", "p/m"}, "", false},
		{[]string{"--", "-s", "ses_4"}, "", false},
		{[]string{"-s"}, "", false},
	}
	for _, tc := range cases {
		got, ok := flagValue(tc.args, "--session", "-s")
		if got != tc.want || ok != tc.found {
			t.Errorf("flagValue(%v) = %q,%v want %q,%v", tc.args, got, ok, tc.want, tc.found)
		}
	}
}

func TestOpenResumeFlag(t *testing.T) {
	env := environment{argv0: "opencode", interactive: true, inTern: true}
	got := decide(env, []string{"--open-resume"})
	if got.kind != decideNative || !got.openResume {
		t.Fatalf("decision = %+v", got)
	}
	for _, a := range got.args {
		if a == "--open-resume" {
			t.Fatalf("--open-resume leaked into args: %v", got.args)
		}
	}
}

func TestFindRealOpencodeSkipsSelf(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "realbin")
	if err := os.WriteFile(real, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "opencode")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if !sameExecutable(real, link) {
		t.Fatal("sameExecutable should see through the symlink")
	}
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("y"), 0o755); err != nil {
		t.Fatal(err)
	}
	if sameExecutable(real, other) {
		t.Fatal("sameExecutable false positive")
	}
}

func TestDecideSubcommandHelpPassesThrough(t *testing.T) {
	env := shimEnv()
	env.argv0 = "topencode"
	if got := decide(env, []string{"run", "--help"}); got.kind != decidePassthrough {
		t.Fatalf("run --help kind = %v, want passthrough", got.kind)
	}
	if got := decide(env, []string{"--help"}); got.kind != decideLocalHelp {
		t.Fatalf("bare --help kind = %v, want localHelp", got.kind)
	}
}

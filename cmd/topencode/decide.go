package main

type decisionKind int

const (
	decideNative decisionKind = iota
	decidePassthrough
	decideLocalHelp
	decideLocalVersion
)

type environment struct {
	argv0       string
	interactive bool
	inTern      bool
	ternTSP     string
	nativeEnv   string
}

type decision struct {
	kind       decisionKind
	args       []string
	openResume bool
}

var nonChatSubcommands = map[string]bool{
	"acp": true, "api": true, "attach": true, "auth": true,
	"completions": true, "debug": true, "help": true, "machine": true,
	"mcp": true, "mini": true, "models": true, "pair": true,
	"plugin": true, "reload": true, "run": true, "serve": true,
	"service": true, "session": true, "stats": true, "uninstall": true,
	"update": true, "upgrade": true, "web": true,
}

var valueFlags = map[string]bool{
	"-m": true, "--model": true, "--agent": true, "--prompt": true,
	"-p": true, "--port": true, "--hostname": true, "--log-level": true,
	"--server": true, "-s": true, "--session": true,
}

var serverFlags = map[string]bool{
	"--server": true, "--standalone": true, "--port": true, "--hostname": true,
}

func flagName(token string) string {
	for i := 0; i < len(token); i++ {
		if token[i] == '=' {
			return token[:i]
		}
	}
	return token
}

func stripPluginFlags(args []string) (rest []string, plain, agentBlock, openResume bool) {
	rest = []string{}
	for _, a := range args {
		switch a {
		case "--plain":
			plain = true
		case "--agent-block":
			agentBlock = true
		case "--open-resume":
			openResume = true
		default:
			rest = append(rest, a)
		}
	}
	return rest, plain, agentBlock, openResume
}

func firstPositional(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", true
		}
		if len(tok) > 0 && tok[0] == '-' && tok != "-" {
			if valueFlags[flagName(tok)] && flagName(tok) == tok && i+1 < len(args) {
				i++
			}
			continue
		}
		return tok, false
	}
	return "", false
}

func hasServerFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if serverFlags[flagName(a)] {
			return true
		}
	}
	return false
}

func hasHelpOrVersion(args []string) (help, version bool) {
	for _, a := range args {
		if a == "--" {
			return help, version
		}
		switch a {
		case "-h", "--help":
			help = true
		case "-v", "--version":
			version = true
		}
	}
	return help, version
}

// decide routes one invocation. Native means the TSP surface; every other
// outcome execs the real opencode with the returned args.
func decide(env environment, args []string) decision {
	rest, plain, agentBlock, openResume := stripPluginFlags(args)
	isShim := env.argv0 == "opencode" || env.argv0 == "opencode.exe"

	help, ver := hasHelpOrVersion(rest)
	pos, afterDashDash := firstPositional(rest)
	if !isShim && (afterDashDash || !nonChatSubcommands[pos]) {
		if help {
			return decision{kind: decideLocalHelp, args: rest}
		}
		if ver {
			return decision{kind: decideLocalVersion, args: rest}
		}
	}

	passthrough := decision{kind: decidePassthrough, args: rest, openResume: openResume}
	switch {
	case plain:
		return passthrough
	case hasFlag(rest, "--completions"):
		return passthrough
	case isShim && (help || ver):
		return passthrough
	case env.ternTSP == "0" || env.nativeEnv == "0":
		return passthrough
	case !env.interactive:
		return passthrough
	case hasServerFlag(rest):
		return passthrough
	case !afterDashDash && nonChatSubcommands[pos]:
		return passthrough
	case !env.inTern && !agentBlock:
		return passthrough
	}
	return decision{kind: decideNative, args: rest, openResume: openResume}
}

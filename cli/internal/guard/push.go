package guard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A push that names no destination (bare, remote only, HEAD or @) goes to
// whatever the checked-out branch says, so the branch has to be read. Anything
// that stops it being read, a detached HEAD included, is a refusal.

const unreadableBranch = "cannot read the current branch"

type pushHit struct {
	rule   string
	reason string // "" means the rule's own reason
}

type pushCmd struct {
	global      []string // the -C, --git-dir and --work-tree options, replayed when reading the repo
	pushDefault string   // from -c push.default=
	pushSpecs   []string // from -c remote.<name>.push=
	// redirected is set when something before git (GIT_DIR=, GIT_CONFIG_*=, env -C) points it somewhere the
	// guard does not read; an implicit push is then refused as unreadable.
	redirected bool
	args       []string // everything after the push subcommand
}

// redirectsGit reports whether a word before git changes which repo or config git reads.
func redirectsGit(t string) bool {
	if k, _, ok := strings.Cut(t, "="); ok && strings.HasPrefix(k, "GIT_") {
		return true
	}
	return t == "-C" || t == "--chdir" || strings.HasPrefix(t, "--chdir=") || t == "-S" || t == "--split-string" || strings.HasPrefix(t, "--split-string=")
}

// parsePush reads a segment whose git subcommand is push. `git stash push`
// and the like are not pushes.
// gitBoolGlobal is every git global option that takes no value.
var gitBoolGlobal = map[string]bool{
	"-p": true, "--paginate": true, "-P": true, "--no-pager": true, "--bare": true, "--no-replace-objects": true,
	"--no-lazy-fetch": true, "--literal-pathspecs": true, "--glob-pathspecs": true, "--noglob-pathspecs": true,
	"--icase-pathspecs": true, "--no-optional-locks": true, "--no-advice": true, "--exec-path": true,
	"--html-path": true, "--man-path": true, "--info-path": true, "-v": true, "--version": true, "-h": true, "--help": true,
}

func parsePush(tok []string) (pushCmd, bool) {
	var p pushCmd
	i := 0
	for i < len(tok) && !isGit(tok[i]) {
		p.redirected = p.redirected || redirectsGit(tok[i])
		i++
	}
	for i++; i < len(tok); i++ {
		t := tok[i]
		switch {
		case (t == "-C" || t == "--git-dir" || t == "--work-tree") && i+1 < len(tok):
			p.global = append(p.global, t, tok[i+1])
			i++
		case strings.HasPrefix(t, "--git-dir=") || strings.HasPrefix(t, "--work-tree="):
			p.global = append(p.global, t)
		case t == "-c" && i+1 < len(tok):
			if k, v, ok := strings.Cut(tok[i+1], "="); ok && strings.EqualFold(k, "push.default") {
				p.pushDefault = v
			} else if lk := strings.ToLower(k); ok && strings.HasPrefix(lk, "remote.") && strings.HasSuffix(lk, ".push") {
				p.pushSpecs = append(p.pushSpecs, v)
			} else if strings.HasPrefix(lk, "branch.") || strings.HasPrefix(lk, "remote.") || strings.HasPrefix(lk, "push.") {
				// Any other key git reads while choosing a push destination (branch.*.merge, remote.*.mirror,
				// pushRemote, ...) is not replayed into the reads below, so the push is judged unreadable.
				p.redirected = true
			}
			i++
		case strings.HasPrefix(t, "--config-env="):
			p.redirected = true
		case t == "--config-env" && i+1 < len(tok):
			// The value comes from the environment, which the guard cannot see.
			p.redirected = true
			i++
		case (t == "--namespace" || t == "--attr-source") && i+1 < len(tok):
			i++
		case strings.HasPrefix(t, "-"):
			if !strings.Contains(t, "=") && !gitBoolGlobal[t] && i+1 < len(tok) && i+2 < len(tok) && tok[i+2] == "push" {
				// An option git may read a value for, followed by "<value> push": which word is the
				// subcommand depends on git's option table, so judge it as a push (fail closed).
				p.redirected = true
				p.args = tok[i+3:]
				return p, true
			}
		default:
			p.args = tok[i+1:]
			return p, t == "push"
		}
	}
	return p, false
}

// destinations reports whether the push leaves the destination to the current
// branch (implicit), whether it pushes matching branches, and force.
func (p pushCmd) destinations() (implicit, matching, force bool) {
	var pos []string
	tagsOnly := false
	for i := 0; i < len(p.args); i++ {
		t := p.args[i]
		if strings.HasPrefix(t, "#") {
			break
		}
		if at := strings.IndexAny(t, "<>"); at >= 0 {
			// A redirection is not a refspec. A bare operator also takes the next word.
			if strings.Trim(t, "<>0123456789") == "" {
				i++
			}
			continue
		}
		switch {
		case t == "-o" || t == "--push-option" || t == "--receive-pack" || t == "--exec" || t == "--repo":
			i++
		case t == "--tags":
			tagsOnly = true
		case strings.HasPrefix(t, "--force"):
			force = true
		case shortFlags.MatchString(t):
			force = force || strings.Contains(t, "f")
			if strings.HasSuffix(t, "o") {
				i++
			}
		case strings.HasPrefix(t, "-"):
		default:
			pos = append(pos, t)
		}
	}
	if len(pos) < 2 {
		return !tagsOnly, false, force // --tags with no refspec pushes tags only
	}
	for _, spec := range pos[1:] {
		bare := strings.TrimPrefix(spec, "+")
		switch bare {
		case "HEAD", "@":
			implicit = true
			force = force || bare != spec
		case ":":
			matching = true
			force = force || bare != spec
		}
	}
	return implicit, matching, force
}

// gitRead runs a read-only git query. found is false when git answers "no such
// key" (exit 1); any other failure is an error.
func gitRead(cwd string, global []string, args ...string) (out string, found bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	argv := append(append([]string{"-C", cwd}, global...), args...)
	b, err := exec.CommandContext(ctx, "git", argv...).Output()
	var exit *exec.ExitError
	if args[0] == "config" && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(b)), true, nil
}

// implicitHit decides a push with no explicit destination, run from cwd
// ("" when the directory cannot be known).
func implicitHit(p pushCmd, cwd string, switchedToTrunk bool) *pushHit {
	implicit, matching, force := p.destinations()
	if !implicit && !matching {
		return nil
	}
	rule := ruleDirectPush
	if force {
		rule = ruleForcePush
	}
	trunk := &pushHit{rule: rule}
	unreadable := &pushHit{rule: rule, reason: unreadableBranch}
	if matching || switchedToTrunk {
		return trunk
	}
	if cwd == "" || p.redirected {
		return unreadable
	}
	// A configured push refspec overrides push.default for a push that names none. Any remote's counts: which
	// one the push uses depends on more config than is worth replaying, and refusing too much is the safe side.
	specs := p.pushSpecs
	configured, found, err := gitRead(cwd, p.global, "config", "--get-regexp", `^remote\..*\.push$`)
	if err != nil {
		return unreadable
	}
	if found {
		for _, line := range strings.Split(configured, "\n") {
			if _, v, ok := strings.Cut(line, " "); ok {
				specs = append(specs, v)
			}
		}
	}
	for _, spec := range specs {
		if pushSpecReachesTrunk(spec) {
			return trunk
		}
	}
	// A mirror remote pushes every ref, trunk included.
	mirrors, found, err := gitRead(cwd, p.global, "config", "--type=bool", "--get-regexp", `^remote\..*\.mirror$`)
	if err != nil {
		return unreadable
	}
	if found {
		for _, line := range strings.Split(mirrors, "\n") {
			if strings.HasSuffix(line, " true") {
				return trunk
			}
		}
	}
	branch, _, err := gitRead(cwd, p.global, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || branch == "" || branch == "HEAD" {
		return unreadable
	}
	if trunkSet[strings.TrimPrefix(branch, "heads/")] {
		return trunk
	}
	mode := p.pushDefault
	if mode == "" {
		if mode, _, err = gitRead(cwd, p.global, "config", "--get", "push.default"); err != nil {
			return unreadable
		}
	}
	switch mode {
	case "matching":
		return trunk
	case "upstream", "tracking":
		// The destination is the branch @{u} names on its remote.
		merge, found, err := gitRead(cwd, p.global, "config", "--get", "branch."+branch+".merge")
		if err != nil {
			return unreadable
		}
		if t, _ := trunkRef(merge); found && t {
			return trunk
		}
	}
	return nil
}

// pushSpecReachesTrunk reports whether a push refspec's destination is trunk, or a pattern that can match it.
func pushSpecReachesTrunk(spec string) bool {
	if t, _ := trunkRef(spec); t {
		return true
	}
	dst := strings.TrimPrefix(spec, "+")
	if i := strings.LastIndex(dst, ":"); i >= 0 {
		dst = dst[i+1:]
	}
	if dst == "" {
		// ":" and "+:" push matching branches, trunk included; "src:" leaves the destination to git.
		return true
	}
	star := strings.Index(dst, "*")
	if star < 0 {
		return false
	}
	pre, post := dst[:star], dst[star+1:]
	for name := range trunkSet {
		for _, ref := range []string{"refs/heads/" + name, "heads/" + name, name} {
			if len(ref) >= len(pre)+len(post) && strings.HasPrefix(ref, pre) && strings.HasSuffix(ref, post) {
				return true
			}
		}
	}
	return false
}

// changeDir follows `cd`. It returns "" for a target that cannot be known from
// the text alone.
func changeDir(cwd string, args []string) string {
	var targets []string
	for _, a := range args {
		if a != "-P" && a != "-L" && a != "--" && !strings.ContainsAny(a, "<>") {
			targets = append(targets, a)
		}
	}
	if len(targets) > 1 {
		return ""
	}
	to := "~"
	if len(targets) == 1 {
		to = targets[0]
	}
	if to == "-" || strings.ContainsAny(to, "$*?[") {
		return ""
	}
	if to == "~" || strings.HasPrefix(to, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		to = home + to[1:]
	}
	if filepath.IsAbs(to) {
		return to
	}
	if cwd == "" {
		return ""
	}
	return filepath.Join(cwd, to)
}

func switchesToTrunk(tok []string) bool {
	for i, t := range tok {
		if isGit(t) && i+1 < len(tok) && (tok[i+1] == "checkout" || tok[i+1] == "switch") {
			for _, a := range tok[i+2:] {
				if a == "--" {
					return false
				}
				if trunkSet[a] {
					return true
				}
			}
		}
	}
	return false
}

// commandWord is the word a segment runs, past builtin, command, env and VAR=value prefixes.
func commandWord(tok []string) string {
	for _, t := range tok {
		switch {
		case t == "builtin" || t == "command" || t == "env" || t == "exec" || t == "-p" || t == "--":
		case strings.Contains(t, "=") && !strings.HasPrefix(t, "-"):
		default:
			return t
		}
	}
	return ""
}

// setsGitEnv reports whether a segment sets a GIT_* variable for the commands after it: a bare assignment, or
// export, declare, typeset, readonly or local of one.
func setsGitEnv(tok []string) bool {
	if len(tok) == 0 {
		return false
	}
	switch tok[0] {
	case "export", "declare", "typeset", "readonly", "local":
		for _, t := range tok[1:] {
			if strings.HasPrefix(t, "GIT_") {
				return true
			}
		}
		return false
	}
	git := false
	for _, t := range tok {
		k, _, ok := strings.Cut(t, "=")
		if !ok || strings.HasPrefix(t, "-") {
			return false // a command runs: its own VAR= prefixes are parsePush's to read
		}
		git = git || strings.HasPrefix(k, "GIT_")
	}
	return git
}

// writesGitState reports whether a segment changes what an implicit push reads: a git config write, a ref or
// symbolic-ref update, a branch rename or copy, or a worktree change.
func writesGitState(tok []string) bool {
	for i, t := range tok {
		if !isGit(t) {
			continue
		}
		var sub string
		var rest []string
		for j := i + 1; j < len(tok); j++ {
			if a := tok[j]; a == "-C" || a == "-c" || a == "--git-dir" || a == "--work-tree" {
				j++
			} else if !strings.HasPrefix(a, "-") {
				sub, rest = a, tok[j+1:]
				break
			}
		}
		switch sub {
		case "symbolic-ref", "update-ref", "worktree":
			return true
		case "remote":
			// add, set-url, rename, remove, set-branches, set-head change where a later push goes.
			for _, a := range rest {
				switch a {
				case "add", "set-url", "rename", "remove", "rm", "set-branches", "set-head":
					return true
				}
			}
		case "branch":
			for _, a := range rest {
				switch a {
				case "-m", "-M", "-c", "-C", "--move", "--copy", "-u", "--set-upstream-to", "--unset-upstream":
					return true
				}
				if strings.HasPrefix(a, "--set-upstream-to=") {
					return true
				}
			}
		case "config":
			read := false
			for _, a := range rest {
				switch a {
				case "--get", "--get-all", "--get-regexp", "--get-urlmatch", "--list", "-l", "get", "list", "--show-origin":
					read = true
				}
			}
			if !read {
				return true
			}
		}
	}
	return false
}

// checksOut reports a git checkout or switch anywhere in the segment, whatever global options (-C, -c,
// --git-dir) come before it: the branch it lands on decides where a later implicit push goes.
func checksOut(tok []string) bool {
	for i, t := range tok {
		if isGit(t) {
			for _, a := range tok[i+1:] {
				if a == "checkout" || a == "switch" {
					return true
				}
			}
		}
	}
	return false
}

// changesDir reports a segment that may move the shell: cd, pushd or popd as its command, or named anywhere
// after eval or inside a compound construct.
func changesDir(s lexSeg) bool {
	isCd := func(w string) bool { return w == "cd" || w == "pushd" || w == "popd" }
	w := commandWord(s.tok)
	return isCd(w) || (s.scoped || w == "eval") && slices.ContainsFunc(s.tok, isCd)
}

// movesState reports whether cmd, at any depth, changes directory or switches branch.
func movesState(cmd string) bool {
	segs, _ := lexCommand(cmd)
	for _, s := range segs {
		if changesDir(s) || setsGitEnv(s.tok) || writesGitState(s.tok) || checksOut(s.tok) {
			return true
		}
		if slices.ContainsFunc(s.nested, movesState) {
			return true
		}
	}
	return false
}

// implicitPush walks the command in order and returns the first push with no
// explicit destination that must be refused. A cd is followed only at the top
// level and unconditionally (`;` or newline on both sides); any other leaves
// the directory unknown. Nested text is read where it appears.
func implicitPush(cmd, cwd string, switched, top bool) *pushHit {
	segs, bad := lexCommand(cmd)
	startCwd, startSwitched := cwd, switched
	for _, s := range segs {
		for _, n := range s.nested {
			if h := implicitPush(n, cwd, switched, false); h != nil {
				return h
			}
		}
		// It may have run in this shell (eval), so what it moves is unknown from here on.
		if slices.ContainsFunc(s.nested, movesState) {
			cwd = ""
		}
		tok := s.tok
		if len(tok) == 0 {
			continue
		}
		if changesDir(s) {
			if top && s.alone && (tok[0] == "cd" || tok[0] == "pushd") {
				cwd = changeDir(cwd, tok[1:])
				continue
			}
			cwd = ""
		}
		if setsGitEnv(tok) || writesGitState(tok) {
			// export GIT_DIR=..., or a git config/ref/branch write: the state read below would be the state
			// before it ran, so a later implicit push is unreadable.
			cwd = ""
			continue
		}
		if switchesToTrunk(tok) {
			switched = true
		} else if checksOut(tok) {
			// `git -C x checkout hee-haw`, `git checkout -`, `git switch @{-1}`: the branch is not read
			// here, so a later implicit push is unreadable rather than assumed off trunk.
			cwd = ""
		}
		if p, ok := parsePush(tok); ok {
			if h := implicitHit(p, cwd, switched); h != nil {
				return h
			}
		}
	}
	if bad >= 0 {
		return implicitPush(cmd[:bad]+cmd[bad+1:], startCwd, startSwitched, false)
	}
	return nil
}

// Package land runs the one-commit land flow: gather facts, ask the core,
// squash when that is the only thing standing in the way, ask again, then
// push the branch and fast-forward trunk to it.
package land

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

type Tests struct {
	Ran      bool   `json:"ran"`
	ExitCode *int   `json:"exit_code"`
	Command  string `json:"command"`
}

type Facts struct {
	Branch       string   `json:"branch"`
	Trunk        string   `json:"trunk"`
	CommitsAhead int      `json:"commits_ahead"`
	Behind       int      `json:"behind"`
	Dirty        bool     `json:"dirty"`
	Subject      string   `json:"subject"`
	Trailers     []string `json:"trailers"`
	Tests        Tests    `json:"tests"`
}

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Verdict struct {
	OK       bool      `json:"ok"`
	Problems []Problem `json:"problems"`
}

type Checker func(Facts) (Verdict, error)

type Options struct {
	Dir      string
	Remote   string
	Trunk    string // empty: origin's HEAD
	Message  string // subject for the squashed commit; empty: the oldest commit's subject
	Trailers []string
	TestCmd  string
	DryRun   bool
	Log      io.Writer
}

type Result struct {
	SHA      string
	Trunk    string
	Branch   string
	Squashed bool
	FromHEAD string
}

var ErrRefused = errors.New("land refused")

type git struct{ dir string }

func (g git) run(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = g.dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (g git) count(rng string) (int, error) {
	s, err := g.run("rev-list", "--count", rng)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(s)
}

func DetectTrunk(dir, remote string) (string, error) {
	g := git{dir}
	ref, err := g.run("symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD")
	if err != nil {
		return "", fmt.Errorf("cannot tell %s's trunk (run `git remote set-head %s --auto` or pass --trunk): %w", remote, remote, err)
	}
	return strings.TrimPrefix(ref, remote+"/"), nil
}

func gather(g git, o Options, tests Tests) (Facts, error) {
	f := Facts{Trunk: o.Trunk, Trailers: o.Trailers, Tests: tests}
	var err error
	if f.Branch, err = g.run("rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return f, err
	}
	st, err := g.run("status", "--porcelain")
	if err != nil {
		return f, err
	}
	f.Dirty = st != ""
	up := o.Remote + "/" + o.Trunk
	if f.CommitsAhead, err = g.count(up + "..HEAD"); err != nil {
		return f, err
	}
	if f.Behind, err = g.count("HEAD.." + up); err != nil {
		return f, err
	}
	f.Subject = o.Message
	if f.Subject == "" && f.CommitsAhead > 0 {
		if f.Subject, err = g.run("log", "--reverse", "--format=%s", up+"..HEAD"); err != nil {
			return f, err
		}
		f.Subject, _, _ = strings.Cut(f.Subject, "\n")
	}
	return f, nil
}

func runTests(dir, cmdline string, log io.Writer) Tests {
	if cmdline == "" {
		return Tests{}
	}
	cmd := exec.Command("sh", "-c", cmdline)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = log, log
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = 127
		}
	}
	return Tests{Ran: true, ExitCode: &code, Command: cmdline}
}

func onlySquash(v Verdict) bool {
	if v.OK || len(v.Problems) == 0 {
		return false
	}
	for _, p := range v.Problems {
		if p.Code != "squash_needed" {
			return false
		}
	}
	return true
}

func refused(v Verdict) error {
	msgs := make([]string, len(v.Problems))
	for i, p := range v.Problems {
		msgs[i] = "  - " + p.Message
	}
	return fmt.Errorf("%w:\n%s", ErrRefused, strings.Join(msgs, "\n"))
}

func Run(o Options, check Checker) (Result, error) {
	g := git{o.Dir}
	if o.Remote == "" {
		o.Remote = "origin"
	}
	if _, err := g.run("fetch", "--quiet", o.Remote); err != nil {
		return Result{}, err
	}
	if o.Trunk == "" {
		t, err := DetectTrunk(o.Dir, o.Remote)
		if err != nil {
			return Result{}, err
		}
		o.Trunk = t
	}
	tests := runTests(o.Dir, o.TestCmd, o.Log)
	f, err := gather(g, o, tests)
	if err != nil {
		return Result{}, err
	}
	res := Result{Trunk: o.Trunk, Branch: f.Branch}
	if res.FromHEAD, err = g.run("rev-parse", "HEAD"); err != nil {
		return res, err
	}
	v, err := check(f)
	if err != nil {
		return res, err
	}
	if onlySquash(v) {
		if o.DryRun {
			return res, fmt.Errorf("%w (dry run): would squash %d commits into one", ErrRefused, f.CommitsAhead)
		}
		body, err := g.run("log", "--reverse", "--format=- %s", o.Remote+"/"+o.Trunk+"..HEAD")
		if err != nil {
			return res, err
		}
		base, err := g.run("merge-base", "HEAD", o.Remote+"/"+o.Trunk)
		if err != nil {
			return res, err
		}
		if _, err := g.run("reset", "--soft", base); err != nil {
			return res, err
		}
		msg := f.Subject + "\n\n" + body
		if len(o.Trailers) > 0 {
			msg += "\n\n" + strings.Join(o.Trailers, "\n")
		}
		if _, err := g.run("commit", "--quiet", "-m", msg); err != nil {
			return res, fmt.Errorf("%w (the pre-squash HEAD was %s; `git reset --hard %s` restores it)", err, res.FromHEAD, res.FromHEAD)
		}
		res.Squashed = true
		fmt.Fprintf(o.Log, "morana land: squashed %d commits (pre-squash HEAD %s)\n", f.CommitsAhead, res.FromHEAD)
		if f, err = gather(g, o, tests); err != nil {
			return res, err
		}
		if v, err = check(f); err != nil {
			return res, err
		}
	} else if v.OK && len(o.Trailers) > 0 && !o.DryRun {
		if err := amendTrailers(g, o.Trailers); err != nil {
			return res, err
		}
	}
	if !v.OK {
		return res, refused(v)
	}
	if res.SHA, err = g.run("rev-parse", "HEAD"); err != nil {
		return res, err
	}
	if o.DryRun {
		return res, nil
	}
	if _, err := g.run("push", "--quiet", "--force-with-lease", o.Remote, "HEAD:refs/heads/"+f.Branch); err != nil {
		return res, err
	}
	// Fast-forward only: a trunk that moved since the fetch refuses, never overwrites.
	if _, err := g.run("push", "--quiet", o.Remote, res.SHA+":refs/heads/"+o.Trunk); err != nil {
		return res, fmt.Errorf("trunk %s did not fast-forward (rebase and land again): %w", o.Trunk, err)
	}
	return res, nil
}

func amendTrailers(g git, trailers []string) error {
	msg, err := g.run("log", "-1", "--format=%B")
	if err != nil {
		return err
	}
	missing := []string{}
	for _, t := range trailers {
		if !strings.Contains(msg, t) {
			missing = append(missing, t)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	_, err = g.run("commit", "--quiet", "--amend", "-m", strings.TrimRight(msg, "\n")+"\n\n"+strings.Join(missing, "\n"))
	return err
}

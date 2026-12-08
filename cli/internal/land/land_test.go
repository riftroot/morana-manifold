package land

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func setup(t *testing.T) (work, bare string) {
	t.Helper()
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "t")
	}
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	root := t.TempDir()
	bare = filepath.Join(root, "remote.git")
	work = filepath.Join(root, "work")
	sh(t, root, "init", "--quiet", "--bare", "--initial-branch=hee-haw", bare)
	sh(t, root, "clone", "--quiet", bare, work)
	sh(t, work, "checkout", "--quiet", "-b", "hee-haw")
	os.WriteFile(filepath.Join(work, "a"), []byte("1"), 0o644)
	sh(t, work, "add", "a")
	sh(t, work, "commit", "--quiet", "-m", "seed")
	sh(t, work, "push", "--quiet", "origin", "hee-haw")
	sh(t, work, "remote", "set-head", "origin", "hee-haw")
	sh(t, work, "checkout", "--quiet", "-b", "feat")
	for i, s := range []string{"feat: first part", "second part", "third part"} {
		os.WriteFile(filepath.Join(work, "a"), []byte(s), 0o644)
		sh(t, work, "commit", "--quiet", "-am", s)
		_ = i
	}
	return work, bare
}

// policy stands in for the core's /v1/land/check with the same codes.
func policy(f Facts) (Verdict, error) {
	v := Verdict{}
	if f.Dirty {
		v.Problems = append(v.Problems, Problem{"dirty", "dirty"})
	}
	if f.Behind > 0 {
		v.Problems = append(v.Problems, Problem{"behind", "behind"})
	}
	if f.CommitsAhead > 1 {
		v.Problems = append(v.Problems, Problem{"squash_needed", "squash"})
	}
	if !f.Tests.Ran || *f.Tests.ExitCode != 0 {
		v.Problems = append(v.Problems, Problem{"tests_failed", "tests"})
	}
	v.OK = len(v.Problems) == 0
	return v, nil
}

func TestLandSquashesAndFastForwardsTrunk(t *testing.T) {
	work, bare := setup(t)
	res, err := Run(Options{Dir: work, TestCmd: "true", Trailers: []string{"Conductor-Task: 7"}, Log: io.Discard}, policy)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Squashed || res.Trunk != "hee-haw" {
		t.Fatalf("result %+v", res)
	}
	if got := sh(t, bare, "rev-parse", "hee-haw"); got != res.SHA {
		t.Fatalf("remote trunk %s, landed %s", got, res.SHA)
	}
	if n := sh(t, bare, "rev-list", "--count", "hee-haw"); n != "2" {
		t.Fatalf("trunk has %s commits, want seed + one land", n)
	}
	msg := sh(t, bare, "log", "-1", "--format=%B", "hee-haw")
	if !strings.HasPrefix(msg, "feat: first part") || !strings.Contains(msg, "Conductor-Task: 7") || !strings.Contains(msg, "- third part") {
		t.Fatalf("message:\n%s", msg)
	}
}

func TestLandRefusesFailingTestsAndTouchesNothing(t *testing.T) {
	work, bare := setup(t)
	before := sh(t, work, "rev-parse", "HEAD")
	trunk := sh(t, bare, "rev-parse", "hee-haw")
	_, err := Run(Options{Dir: work, TestCmd: "exit 3", Log: io.Discard}, policy)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("failing tests landed: %v", err)
	}
	if sh(t, work, "rev-parse", "HEAD") != before || sh(t, bare, "rev-parse", "hee-haw") != trunk {
		t.Fatal("a refused land changed HEAD or trunk")
	}
}

func TestLandRefusesWhenTrunkMoved(t *testing.T) {
	work, bare := setup(t)
	other := filepath.Join(filepath.Dir(bare), "other")
	sh(t, filepath.Dir(bare), "clone", "--quiet", "--branch", "hee-haw", bare, other)
	os.WriteFile(filepath.Join(other, "b"), []byte("x"), 0o644)
	sh(t, other, "add", "b")
	sh(t, other, "commit", "--quiet", "-m", "someone else")
	sh(t, other, "push", "--quiet", "origin", "hee-haw")
	_, err := Run(Options{Dir: work, TestCmd: "true", Log: io.Discard}, policy)
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "behind") {
		t.Fatalf("behind branch landed: %v", err)
	}
}

func TestDryRunDoesNotSquash(t *testing.T) {
	work, _ := setup(t)
	before := sh(t, work, "rev-parse", "HEAD")
	if _, err := Run(Options{Dir: work, TestCmd: "true", DryRun: true, Log: io.Discard}, policy); !errors.Is(err, ErrRefused) {
		t.Fatalf("dry run: %v", err)
	}
	if sh(t, work, "rev-parse", "HEAD") != before {
		t.Fatal("dry run rewrote HEAD")
	}
}

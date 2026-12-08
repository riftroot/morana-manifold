package guard

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// repoOn is a fresh repo with one commit, checked out on branch. The machine's
// own git config is hidden so push.default is only what the test sets.
func repoOn(t *testing.T, branch string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", branch)
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "i")
	return dir
}

func TestImplicitPushReadsTheRightBranch(t *testing.T) {
	trunk := repoOn(t, "hee-haw")
	feature := repoOn(t, "wt/x")
	detached := repoOn(t, "wt/y")
	gitIn(t, detached, "checkout", "-q", "--detach")
	notRepo := t.TempDir()

	upstream := repoOn(t, "wt/z")
	gitIn(t, upstream, "config", "branch.wt/z.remote", ".")
	gitIn(t, upstream, "config", "branch.wt/z.merge", "refs/heads/hee-haw")

	matching := repoOn(t, "wt/m")
	gitIn(t, matching, "config", "push.default", "matching")

	check := func(cwd, cmd, decision, reason string) {
		t.Helper()
		in := bashCall(cmd)
		in.Cwd = cwd
		v := Evaluate(in)
		if v.Decision != decision || (reason != "" && v.Reason != reason) {
			t.Errorf("%q in %s: got %s %q, want %s %q", cmd, filepath.Base(cwd), v.Decision, v.Reason, decision, reason)
		}
	}
	// A configured push refspec reaching trunk, or anything before git that redirects it, is refused.
	pushspec := repoOn(t, "wt/p")
	gitIn(t, pushspec, "config", "remote.origin.push", "HEAD:refs/heads/hee-haw")
	wildcard := repoOn(t, "wt/w")
	gitIn(t, wildcard, "config", "remote.origin.push", "refs/heads/*:refs/heads/*")
	narrow := repoOn(t, "wt/n")
	gitIn(t, narrow, "config", "remote.origin.push", "refs/heads/wt/*:refs/heads/wt/*")
	check(pushspec, "git push", Deny, "")
	check(wildcard, "git push origin", Deny, "")
	check(feature, "git -c remote.origin.push=HEAD:main push", Deny, "")
	check(narrow, "git push", Allow, "")
	check(feature, "GIT_DIR=/elsewhere/.git git push", Deny, unreadableBranch)
	check(feature, "env -C /elsewhere git push", Deny, unreadableBranch)
	check(feature, "git --config-env=remote.origin.push=SPEC push", Deny, unreadableBranch)
	check(feature, "GIT_TRACE=1 git push origin wt/x", Allow, "")
	mirror := repoOn(t, "wt/mi")
	gitIn(t, mirror, "config", "remote.origin.mirror", "true")
	check(mirror, "git push", Deny, "")
	check(feature, "git -c branch.wt/x.merge=refs/heads/hee-haw -c push.default=upstream push", Deny, unreadableBranch)
	check(feature, "git -c remote.origin.mirror=true push", Deny, unreadableBranch)
	check(feature, "git -c branch.wt/x.pushRemote=origin push", Deny, unreadableBranch)
	check(feature, "git -c user.name=x push origin wt/x", Allow, "")
	check(feature, "builtin cd "+trunk+" && git push", Deny, unreadableBranch)
	check(feature, "command cd "+trunk+" && git push", Deny, unreadableBranch)
	check(feature, "popd && git push", Deny, unreadableBranch)
	check(feature, "echo $(git checkout hee-haw) && git push", Deny, "")
	check(feature, "(cd "+trunk+") ; git push", Deny, "")
	check(feature, "echo $(date) && git push", Allow, "")
	check(feature, "(cd "+trunk+" && git push)", Deny, "")
	check(feature, "pushd /tmp; popd; git push", Deny, unreadableBranch)
	check(feature, "export GIT_DIR="+trunk+"/.git; git push", Deny, unreadableBranch)
	check(feature, "GIT_DIR="+trunk+"/.git; git push", Deny, unreadableBranch)
	check(feature, "declare -x GIT_WORK_TREE=/x && git push", Deny, unreadableBranch)
	check(feature, "export PATH=/usr/bin; git push origin wt/x", Allow, "")
	check(feature, "git config push.default matching; git push", Deny, unreadableBranch)
	check(feature, "git config remote.origin.push HEAD:hee-haw && git push", Deny, unreadableBranch)
	check(feature, "git symbolic-ref HEAD refs/heads/hee-haw; git push", Deny, unreadableBranch)
	check(feature, "git branch -m hee-haw && git push", Deny, unreadableBranch)
	check(feature, "git branch -u origin/hee-haw; git push", Deny, unreadableBranch)
	check(feature, "echo $(git config push.default matching) && git push", Deny, unreadableBranch)
	check(feature, "git config --get push.default; git push origin wt/x", Allow, "")
	check(feature, "git branch -a && git push origin wt/x", Allow, "")

	// Fail closed.
	check(detached, "git push", Deny, unreadableBranch)
	check(detached, "git push origin HEAD", Deny, unreadableBranch)
	check(notRepo, "git push", Deny, unreadableBranch)
	check("", "git push", Deny, unreadableBranch)
	check(feature, "cd \"$SOMEWHERE\" && git push", Deny, unreadableBranch)
	check(feature, "git -C /nonexistent-dir push", Deny, unreadableBranch)
	// An explicit destination needs no branch.
	check(detached, "git push origin HEAD:refs/heads/wt/x", Allow, "")
	check(notRepo, "git push origin wt/x", Allow, "")
	// The command's own directory wins over the session's.
	check(feature, "git -C "+trunk+" push", Deny, "")
	check(feature, "cd "+trunk+" && git push", Deny, "")
	check(feature, "bash -c 'cd "+trunk+" && git push origin'", Deny, "")
	// A cd is followed only as an unconditional top-level segment (wyrd 26c83853).
	for _, cmd := range []string{
		"cd " + feature + " && git push",
		"cd " + feature + " || true; git push",
		"cd " + feature + " | git push",
		"cd " + feature + " & git push",
		"true && cd " + feature + "; git push",
		"true &&\ncd " + feature + "; git push",
		"true && # c\ncd " + feature + "; git push",
		"bash -c 'git push'; cd " + feature,
		"(true; cd " + feature + "; true); git push",
		"false && { true; cd " + feature + "; }; git push",
		"if false\nthen\ncd " + feature + "\nfi\ngit push",
		"true # ; cd " + feature + "\ngit push",
		"cat <<E\ncd " + feature + "\nE\ngit push",
		"bash -c 'cd " + feature + "'; git push",
	} {
		check(trunk, cmd, Deny, "")
	}
	check(trunk, "cd "+feature+"; git push origin HEAD:refs/heads/feature", Allow, "")
	check(trunk, "cd "+feature+"; git push", Allow, "")
	check(trunk, "true && true; cd "+feature+"\ngit push && true", Allow, "")
	check(trunk, "git -C "+feature+" push origin HEAD", Allow, "")
	check(feature, "git checkout hee-haw && git merge wt/x && git push", Deny, "")
	check(feature, "git switch main; git push origin HEAD", Deny, "")
	// A checkout the guard cannot read the target of leaves the branch unknown (security review, 2026-12-07).
	check(feature, "git -c x.y=1 checkout hee-haw && git push", Deny, unreadableBranch)
	check(feature, "git -C . switch hee-haw; git push", Deny, unreadableBranch)
	check(feature, "git checkout - && git push", Deny, unreadableBranch)
	check(feature, "git switch @{-1} && git push", Deny, unreadableBranch)
	check(feature, "git checkout wt/y && git push origin wt/y", Allow, "")
	// Second security review (2026-12-07).
	check(feature, "git -c remote.origin.push=: push", Deny, "")
	check(feature, "git -c remote.origin.push=+: push", Deny, "")
	check(feature, "git remote set-url origin ../trunk.git && git push", Deny, unreadableBranch)
	check(feature, "git remote add t ../x && git push t", Deny, unreadableBranch)
	check(feature, "git --attr-source HEAD push", Allow, "")
	check(feature, "git --some-new-opt val push", Deny, "")
	check(feature, "git --no-pager log --oneline -3", Allow, "")
	check(feature, "git remote -v && git push origin wt/x", Allow, "")
	// push.default decides where a nameless push goes.
	check(upstream, "git push", Allow, "")
	check(upstream, "git -c push.default=upstream push", Deny, "")
	gitIn(t, upstream, "config", "push.default", "upstream")
	check(upstream, "git push", Deny, "")
	check(upstream, "git push origin HEAD", Deny, "")
	check(matching, "git push", Deny, "")
	check(feature, "git push origin :", Deny, "")
}

package guard

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Prove runs every active rule against its known-bad call and writes one
// line per rule saying that it blocks. It returns an error naming each rule
// that did not block, so a rule that silently stopped working fails loudly.
// A known-good control call must still pass, so a rule that blocks
// everything is caught too.
func Prove(s Set, w io.Writer) error {
	var failed []string
	fmt.Fprintf(w, "%s: %d rules\n", s, len(Rules(s))+boolInt(s == Lifetime))
	for _, r := range Rules(s) {
		v := Evaluate(r.Bad, s)
		if v.Decision == Allow || v.Rule != r.ID {
			fmt.Fprintf(w, "FAIL  %-18s did not block its known-bad call (decision %s, rule %q)\n", r.ID, v.Decision, v.Rule)
			failed = append(failed, r.ID)
			continue
		}
		fmt.Fprintf(w, "ok    %-18s blocks (%s)\n", r.ID, v.Decision)
	}
	if s == Lifetime {
		if err := proveLock(w); err != nil {
			fmt.Fprintf(w, "FAIL  %-18s %v\n", RuleWorktreeLocked, err)
			failed = append(failed, RuleWorktreeLocked)
		}
	}
	for _, ok := range []Input{bashCall("ls -la"), bashCall("git push origin feature/x")} {
		if v := Evaluate(ok, s); v.Decision != Allow {
			fmt.Fprintf(w, "FAIL  control            %q was blocked by %s\n", ok.ToolInput["command"], v.Rule)
			failed = append(failed, "control")
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d of the active guard rules did not do their job: %v", len(failed), failed)
	}
	fmt.Fprintln(w, "every active rule blocks its known-bad call; known-good calls pass")
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func proveLock(w io.Writer) error {
	tmp, err := os.MkdirTemp("", "morana-prove-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	wt := filepath.Join(tmp, "worktree")
	locks := filepath.Join(tmp, "locks")
	if err := os.MkdirAll(wt, 0o700); err != nil {
		return err
	}
	if _, err := Acquire(locks, wt, "prove-owner", false); err != nil {
		return err
	}
	edit := Input{ToolName: "Edit", ToolInput: map[string]any{"file_path": filepath.Join(wt, "a.txt"), "old_string": "a", "new_string": "b"}}
	v := CheckLock(edit, wt, "prove-intruder", locks)
	if v == nil || v.Decision != Deny || v.Rule != RuleWorktreeLocked {
		return fmt.Errorf("another session's edit in a locked worktree was not refused (%v)", v)
	}
	if own := CheckLock(edit, wt, "prove-owner", locks); own != nil {
		return fmt.Errorf("the owning session was refused: %s", own.Reason)
	}
	fmt.Fprintf(w, "ok    %-18s blocks (deny); the owning session still edits\n", RuleWorktreeLocked)
	return nil
}

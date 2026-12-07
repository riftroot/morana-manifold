package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RuleWorktreeLocked is the Guard Lifetime rule behind worktree locks.
const RuleWorktreeLocked = "worktree-locked"

// Lock claims a worktree for one Claude Code session. Another session's edits
// there are refused until the lock is released.
type Lock struct {
	Worktree string `json:"worktree"`
	Session  string `json:"session"`
	Created  int64  `json:"created"`
}

// LockDir is where lock files live: MORANA_LOCK_DIR, else the user config dir.
func LockDir() (string, error) {
	if d := os.Getenv("MORANA_LOCK_DIR"); d != "" {
		return d, nil
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("guard: no place for lock files: %w", err)
	}
	return filepath.Join(cfg, "morana", "locks"), nil
}

// resolve makes a path absolute and resolves symlinks in its nearest existing
// ancestor, so a symlinked or not-yet-created path compares like the real one.
func resolve(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	cur := abs
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func lockFile(dir, worktree string) string {
	sum := sha256.Sum256([]byte(worktree))
	return filepath.Join(dir, hex.EncodeToString(sum[:8])+".json")
}

// Acquire locks worktree for session. It refuses when another session holds
// it, unless force is set.
func Acquire(dir, worktree, session string, force bool) (Lock, error) {
	if session == "" {
		return Lock{}, errors.New("guard lock: a session id is needed (--session, or MORANA_SESSION)")
	}
	wt, err := resolve(worktree)
	if err != nil {
		return Lock{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Lock{}, err
	}
	f := lockFile(dir, wt)
	if b, err := os.ReadFile(f); err == nil {
		var cur Lock
		if err := json.Unmarshal(b, &cur); err != nil {
			return Lock{}, fmt.Errorf("guard lock: %s is unreadable (%v); remove it by hand", f, err)
		}
		if cur.Session != session && !force {
			return Lock{}, fmt.Errorf("guard lock: %s is locked by session %s since %s; release it with `morana guard unlock --force` if that session is gone",
				wt, cur.Session, time.Unix(cur.Created, 0).UTC().Format(time.RFC3339))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Lock{}, err
	}
	l := Lock{Worktree: wt, Session: session, Created: time.Now().Unix()}
	b, _ := json.Marshal(l)
	if err := os.WriteFile(f, append(b, '\n'), 0o600); err != nil {
		return Lock{}, err
	}
	return l, nil
}

// Release removes the lock on worktree. Another session's lock needs force.
func Release(dir, worktree, session string, force bool) error {
	wt, err := resolve(worktree)
	if err != nil {
		return err
	}
	f := lockFile(dir, wt)
	b, err := os.ReadFile(f)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("guard unlock: %s is not locked", wt)
	}
	if err != nil {
		return err
	}
	var cur Lock
	if err := json.Unmarshal(b, &cur); err == nil && cur.Session != session && !force {
		return fmt.Errorf("guard unlock: %s is locked by session %s; use --force to release it", wt, cur.Session)
	}
	return os.Remove(f)
}

// CheckLock refuses a file edit inside a worktree locked by another session.
// It fails closed: an unreadable lock, or an edit with no known session, is a
// refusal. It returns nil when the call is not an edit or nothing blocks it.
func CheckLock(in Input, cwd, session, dir string) *Verdict {
	c := digest(in)
	if !c.write || c.path == "" {
		return nil
	}
	p := c.path
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	target, err := resolve(p)
	if err != nil {
		return hit(Deny, RuleWorktreeLocked, "cannot resolve "+c.path+" to check worktree locks: "+err.Error())
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return hit(Deny, RuleWorktreeLocked, "cannot read the worktree locks: "+err.Error())
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		f := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(f)
		var l Lock
		if err == nil {
			err = json.Unmarshal(b, &l)
		}
		if err != nil || l.Worktree == "" {
			return hit(Deny, RuleWorktreeLocked, "worktree lock file "+f+" is unreadable; remove it or fix it")
		}
		if target != l.Worktree && !strings.HasPrefix(target, l.Worktree+string(filepath.Separator)) {
			continue
		}
		if session == "" {
			return hit(Deny, RuleWorktreeLocked, fmt.Sprintf("%s is locked by session %s and this call carries no session id", l.Worktree, l.Session))
		}
		if session != l.Session {
			return hit(Deny, RuleWorktreeLocked, fmt.Sprintf("%s is locked by another session (%s); work in your own worktree", l.Worktree, l.Session))
		}
	}
	return nil
}

package guard

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type vector struct {
	Name      string         `json:"name"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
	Decision  string         `json:"decision"`
	Rule      *string        `json:"rule"`
	Tier      *string        `json:"tier"`
}

type vectorFile struct {
	Fixtures map[string][]string `json:"fixtures"`
	Vectors  []vector            `json:"vectors"`
}

var fixtureRE = regexp.MustCompile(`\{\{([A-Z_]+)\}\}`)

func expand(t *testing.T, fx map[string][]string, v any) any {
	switch x := v.(type) {
	case string:
		return fixtureRE.ReplaceAllStringFunc(x, func(m string) string {
			parts, ok := fx[m[2:len(m)-2]]
			if !ok {
				t.Fatalf("unknown fixture %s", m)
			}
			return strings.Join(parts, "")
		})
	case []any:
		for i := range x {
			x[i] = expand(t, fx, x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = expand(t, fx, x[k])
		}
	}
	return v
}

func loadVectors(t *testing.T) []vector {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/guard-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for i := range f.Vectors {
		f.Vectors[i].ToolInput = expand(t, f.Fixtures, f.Vectors[i].ToolInput).(map[string]any)
	}
	return f.Vectors
}

// Both engines read the same file: the full set must give exactly the
// recorded verdict, and Guard Local must give it for free-tier vectors and
// let lifetime-tier ones through.
func TestSharedVectors(t *testing.T) {
	vs := loadVectors(t)
	if len(vs) < 60 {
		t.Fatalf("only %d vectors", len(vs))
	}
	for _, v := range vs {
		in := Input{ToolName: v.ToolName, ToolInput: v.ToolInput}
		want := ""
		if v.Rule != nil {
			want = *v.Rule
		}
		full := Evaluate(in, Lifetime)
		if full.Decision != v.Decision || full.Rule != want {
			t.Errorf("%s: Guard Lifetime gave %s/%q, want %s/%q", v.Name, full.Decision, full.Rule, v.Decision, want)
		}
		local := Evaluate(in, Free)
		switch {
		case v.Tier != nil && *v.Tier == "lifetime":
			if local.Decision != Allow {
				t.Errorf("%s: Guard Local applied a lifetime-only rule: %s/%q", v.Name, local.Decision, local.Rule)
			}
		default:
			if local.Decision != v.Decision || local.Rule != want {
				t.Errorf("%s: Guard Local gave %s/%q, want %s/%q", v.Name, local.Decision, local.Rule, v.Decision, want)
			}
		}
	}
}

func TestEveryRuleHasATierAndAVector(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range loadVectors(t) {
		if v.Rule != nil {
			seen[*v.Rule] = true
		}
	}
	for _, r := range rules {
		if r.Bad.ToolName == "" {
			t.Errorf("rule %s has no known-bad call for guard prove", r.ID)
		}
		if !seen[r.ID] {
			t.Errorf("rule %s has no shared vector", r.ID)
		}
	}
}

func TestProvePassesAndCatchesABrokenRule(t *testing.T) {
	for _, s := range []Set{Free, Lifetime} {
		var out bytes.Buffer
		if err := Prove(s, &out); err != nil {
			t.Fatalf("%s: %v\n%s", s, err, out.String())
		}
	}
	var out bytes.Buffer
	Prove(Lifetime, &out)
	if !strings.Contains(out.String(), "worktree-locked") || !strings.Contains(out.String(), "pipe-to-shell") {
		t.Fatalf("lifetime proof misses rules:\n%s", out.String())
	}
	out.Reset()
	Prove(Free, &out)
	if strings.Contains(out.String(), "pipe-to-shell") {
		t.Fatalf("Guard Local proof lists a lifetime rule:\n%s", out.String())
	}

	// Known-bad: break a rule and watch prove fail, naming it.
	for i := range rules {
		if rules[i].ID != "pipe-to-shell" {
			continue
		}
		orig := rules[i].check
		rules[i].check = func(call) *Verdict { return nil }
		out.Reset()
		err := Prove(Lifetime, &out)
		rules[i].check = orig
		if err == nil || !strings.Contains(err.Error(), "pipe-to-shell") || !strings.Contains(out.String(), "FAIL  pipe-to-shell") {
			t.Fatalf("a broken rule was not caught: err=%v\n%s", err, out.String())
		}
	}
	// And a rule that blocks everything fails the known-good control.
	orig := rules[0].check
	rules[0].check = func(call) *Verdict { return hit(Deny, "secret-literal", "x") }
	out.Reset()
	err := Prove(Free, &out)
	rules[0].check = orig
	if err == nil || !strings.Contains(out.String(), "control") {
		t.Fatalf("an over-blocking rule was not caught: %v\n%s", err, out.String())
	}
}

func edit(path string) Input {
	return Input{ToolName: "Edit", ToolInput: map[string]any{"file_path": path, "old_string": "a", "new_string": "b"}}
}

func TestWorktreeLocks(t *testing.T) {
	tmp := t.TempDir()
	locks := filepath.Join(tmp, "locks")
	wt := filepath.Join(tmp, "wt")
	other := filepath.Join(tmp, "wt-other")
	for _, d := range []string{wt, other} {
		if err := os.MkdirAll(filepath.Join(d, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Acquire(locks, wt, "", false); err == nil {
		t.Fatal("a lock without a session id was granted")
	}
	if _, err := Acquire(locks, wt, "A", false); err != nil {
		t.Fatal(err)
	}
	// Known-bad: another session's edit, in the root, below it, and for a file that does not exist yet.
	for _, p := range []string{filepath.Join(wt, "a.go"), filepath.Join(wt, "sub", "b.go"), filepath.Join(wt, "sub", "new", "c.go")} {
		if v := CheckLock(edit(p), tmp, "B", locks); v == nil || v.Decision != Deny || v.Rule != RuleWorktreeLocked {
			t.Errorf("session B edited %s in A's worktree: %v", p, v)
		}
	}
	if v := CheckLock(edit("sub/b.go"), wt, "B", locks); v == nil {
		t.Error("a relative path in A's worktree was not refused")
	}
	if v := CheckLock(edit(filepath.Join(wt, "a.go")), tmp, "", locks); v == nil {
		t.Error("an edit with no session id was not refused")
	}
	// Known-good: the owner, a sibling directory whose name merely starts the same, and a non-edit.
	for _, c := range []struct {
		in      Input
		session string
	}{
		{edit(filepath.Join(wt, "a.go")), "A"},
		{edit(filepath.Join(other, "a.go")), "B"},
		{bashCall("ls"), "B"},
	} {
		if v := CheckLock(c.in, tmp, c.session, locks); v != nil {
			t.Errorf("%v as %s was refused: %s", c.in.ToolInput, c.session, v.Reason)
		}
	}
	if _, err := Acquire(locks, wt, "B", false); err == nil {
		t.Error("B took A's lock")
	}
	if err := Release(locks, wt, "B", false); err == nil {
		t.Error("B released A's lock")
	}
	if err := Release(locks, wt, "A", false); err != nil {
		t.Fatal(err)
	}
	if v := CheckLock(edit(filepath.Join(wt, "a.go")), tmp, "B", locks); v != nil {
		t.Errorf("an edit after unlock was refused: %s", v.Reason)
	}
	// A corrupt lock file fails closed.
	if err := os.WriteFile(filepath.Join(locks, "bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := CheckLock(edit(filepath.Join(wt, "a.go")), tmp, "A", locks); v == nil || !strings.Contains(v.Reason, "unreadable") {
		t.Errorf("a corrupt lock file did not fail closed: %v", v)
	}
}

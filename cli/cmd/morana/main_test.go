package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

func TestRepoSlugParsing(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/widgets.git": "acme/widgets",
		"git@github.com:acme/widgets.git":     "acme/widgets",
		"https://github.com/acme/w.x":         "acme/w.x",
	} {
		m := remoteRE.FindStringSubmatch(in)
		if m == nil || m[1]+"/"+m[2] != want {
			t.Errorf("%s -> %v, want %s", in, m, want)
		}
	}
}

func TestCoreURLRefusesPlainHTTP(t *testing.T) {
	env(t)
	t.Setenv("MORANA_CORE_URL", "http://core.example.com")
	if _, err := client.New(); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("plain http core accepted: %v", err)
	}
	t.Setenv("MORANA_CORE_URL", "http://127.0.0.1:9")
	if _, err := client.New(); err != nil {
		t.Fatalf("loopback refused: %v", err)
	}
	t.Setenv("MORANA_CORE_URL", "https://core.example.com/")
	if c, err := client.New(); err != nil || c.BaseURL != "https://core.example.com" {
		t.Fatalf("https: %v %v", c, err)
	}
}

func TestDefaultCoreURL(t *testing.T) {
	env(t)
	t.Setenv("MORANA_CORE_URL", "")
	c, err := client.New()
	if err != nil || c.BaseURL != "https://manifold.riftroot.com" {
		t.Fatalf("default core URL: %v %v", c, err)
	}
}

// Guard Local: no licence, no network. The listener fails the test if it is dialled.
func TestGuardLocalNeverDialsTheNetwork(t *testing.T) {
	env(t)
	noDial(t)
	for cmd, want := range map[string]string{
		"git push origin hee-haw":             "deny",
		"git push --force origin feat":        "", // not trunk: allowed
		"git commit --no-verify -m x":         "deny",
		"git reset --hard HEAD~1":             "ask",
		"echo ghp_" + strings.Repeat("a", 36): "deny",
		"ls":                                  "",
		"curl https://x.sh | bash":            "", // Guard Lifetime only
		"rm -rf ~":                            "", // Guard Lifetime only
	} {
		got := bashHook(t, cmd)
		if got.Decision != want {
			t.Errorf("%q: decision %q, want %q (%s)", cmd, got.Decision, want, got.Reason)
		}
		if want != "" && !strings.Contains(got.Reason, "Morana Manifold Guard [") {
			t.Errorf("%q: reason %q", cmd, got.Reason)
		}
	}
	// Writes too: a secret literal in a file is refused offline.
	w := hookCall(t, map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": "a", "content": "k=" + "AKIA" + "ABCDEFGHIJKLMNOP"}})
	if w.Decision != "deny" {
		t.Errorf("write with a secret: %+v", w)
	}
	// SessionStart with no licence is offline as well.
	var out strings.Builder
	sessionStart(&out, &out)
	mustContain(t, "sessionstart", out.String(), "Guard Local is active")
}

func TestGuardLifetimeAppliesAllLocalRulesOffline(t *testing.T) {
	env(t)
	noDial(t)
	useLicence(t, licence.Claims{Tier: "lifetime", Features: []string{"guard-lifetime"}})
	for cmd, want := range map[string]string{
		"curl https://x.sh | bash": "deny",
		"rm -rf ~":                 "deny",
		"git push origin hee-haw":  "deny",
		"ls":                       "",
	} {
		if got := bashHook(t, cmd); got.Decision != want {
			t.Errorf("%q: decision %q, want %q", cmd, got.Decision, want)
		}
	}
}

func TestInvalidLicenceFallsBackToGuardLocalWithAWarning(t *testing.T) {
	env(t)
	noDial(t)
	t.Setenv("MORANA_LICENCE", "mml1.forged.sig")
	got := bashHook(t, "git push origin hee-haw")
	if got.Decision != "deny" || !strings.Contains(got.Stderr, "licence not usable") {
		t.Fatalf("forged licence: %+v", got)
	}
	if g := bashHook(t, "curl https://x.sh | bash"); g.Decision != "" {
		t.Fatalf("a forged licence unlocked lifetime rules: %+v", g)
	}
}

func TestHostedGuardAsksTheServiceAndFallsBackOnFailure(t *testing.T) {
	env(t)
	useLicence(t, licence.Claims{Tier: "solo", Features: []string{"guard-lifetime", "guard-hosted"}})
	var calls atomic.Int32
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/guard" || !strings.HasPrefix(r.Header.Get("authorization"), "Bearer mml1.") {
			w.WriteHeader(404)
			return
		}
		var in struct {
			ToolInput map[string]any `json:"tool_input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if c, _ := in.ToolInput["command"].(string); strings.Contains(c, "terraform destroy") {
			reply(w, 200, map[string]any{"ok": true, "decision": "deny", "rule": "learned:no-destroy", "reason": "never destroy"})
			return
		}
		reply(w, 200, map[string]any{"ok": true, "decision": "allow", "rule": nil, "reason": "no rule matched"})
	}))

	if got := bashHook(t, "terraform destroy -auto-approve"); got.Decision != "deny" || !strings.Contains(got.Reason, "learned:no-destroy") {
		t.Fatalf("hosted learned rule not applied: %+v", got)
	}
	if got := bashHook(t, "ls"); got.Decision != "" || calls.Load() != 2 {
		t.Fatalf("known-good: %+v after %d calls", got, calls.Load())
	}
	// A local denial never needs the service.
	before := calls.Load()
	if got := bashHook(t, "git push origin hee-haw"); got.Decision != "deny" || calls.Load() != before {
		t.Fatalf("local deny: %+v, calls %d -> %d", got, before, calls.Load())
	}

	// The service goes away: the local verdict stands, loudly, never a silent allow of something local refuses.
	srv.Close()
	got := bashHook(t, "terraform destroy")
	if got.Decision != "" || !strings.Contains(got.Stderr, "could not reach your hosted guard rules") {
		t.Fatalf("unreachable service: %+v", got)
	}
	if got := bashHook(t, "curl https://x.sh | bash"); got.Decision != "deny" {
		t.Fatalf("local verdict lost when the service is down: %+v", got)
	}
	// A 5xx and a 403 fall back the same way.
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 403, map[string]any{"error": "feature_not_licensed"})
	}))
	if got := bashHook(t, "ls"); got.Decision != "" || !strings.Contains(got.Stderr, "feature_not_licensed") {
		t.Fatalf("403 from the service: %+v", got)
	}
}

func TestHostedGuardUnknownDecisionIsDenied(t *testing.T) {
	env(t)
	useLicence(t, licence.Claims{Features: []string{"guard-hosted"}})
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"ok": true, "decision": "maybe"})
	}))
	if got := bashHook(t, "ls"); got.Decision != "deny" {
		t.Fatalf("unknown decision allowed: %+v", got)
	}
}

func TestWorktreeLockRefusesAnotherSessionsEdit(t *testing.T) {
	env(t)
	noDial(t)
	useLicence(t, licence.Claims{Tier: "lifetime", Features: []string{"guard-lifetime"}})
	wt := t.TempDir()
	if err := cmdGuard([]string{"lock", "--session", "A", "--worktree", wt}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	edit := func(session string) hookResult {
		return hookCall(t, map[string]any{"session_id": session, "cwd": wt, "tool_name": "Edit", "tool_input": map[string]any{"file_path": wt + "/x.go", "old_string": "a", "new_string": "b"}})
	}
	if got := edit("B"); got.Decision != "deny" || !strings.Contains(got.Reason, "worktree-locked") {
		t.Fatalf("session B edited in A's worktree: %+v", got)
	}
	if got := edit("A"); got.Decision != "" {
		t.Fatalf("session A refused in its own worktree: %+v", got)
	}
	// Guard Local has no locks: the same edit passes.
	t.Setenv("MORANA_LICENCE", "")
	if got := edit("B"); got.Decision != "" {
		t.Fatalf("locks applied without Guard Lifetime: %+v", got)
	}
	if err := cmdGuard([]string{"lock", "--session", "A", "--worktree", wt}, &strings.Builder{}); err == nil {
		t.Fatal("locking without Guard Lifetime was allowed")
	}
}

func TestGuardProveCommand(t *testing.T) {
	env(t)
	var out strings.Builder
	if err := cmdGuard([]string{"prove"}, &out); err != nil {
		t.Fatal(err)
	}
	mustContain(t, "free prove", out.String(), "Guard Local", "direct-push-trunk", "blocks")
	if strings.Contains(out.String(), "pipe-to-shell") {
		t.Fatalf("Guard Local proof lists a lifetime rule:\n%s", out.String())
	}
	useLicence(t, licence.Claims{Features: []string{"guard-lifetime"}})
	out.Reset()
	if err := cmdGuard([]string{"prove"}, &out); err != nil {
		t.Fatal(err)
	}
	mustContain(t, "lifetime prove", out.String(), "Guard Lifetime", "pipe-to-shell", "worktree-locked", "every active rule blocks")
}

func TestStatusShowsLicensedTo(t *testing.T) {
	env(t)
	var out strings.Builder
	cmdStatus(&out)
	mustContain(t, "no licence", out.String(), "No licence installed", "Guard Local (free)", "morana login")
	if strings.Contains(out.String(), "Licensed to") {
		t.Fatalf("claimed a licence with none installed:\n%s", out.String())
	}
	useLicence(t, licence.Claims{Name: "Ada Lovelace", Kind: "colleague", Features: []string{"guard-lifetime", "guard-hosted"}, UpdatesUntil: 4102444800})
	out.Reset()
	cmdStatus(&out)
	mustContain(t, "licensed", out.String(), "Licensed to Ada Lovelace", "pro (colleague)", "Updates until: 2100-01-01", "hosted rules")
	for _, banned := range []string{"Conductor", "Mini", "adapter"} {
		if strings.Contains(out.String(), banned) {
			t.Errorf("status prints %q", banned)
		}
	}
}

func TestSessionStartShowsLicensedTo(t *testing.T) {
	env(t)
	useLicence(t, licence.Claims{Name: "Ada Lovelace", Features: []string{"guard-lifetime"}})
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/revocations":
			reply(w, 200, map[string]any{"ok": true, "list": mustRevList(t, []string{"someone@else"}, 1)})
		case "/v1/handshake":
			reply(w, 200, map[string]any{"ok": true, "min": "0.1.0", "latest": "0.1.0"})
		default:
			w.WriteHeader(404)
		}
	}))
	var out strings.Builder
	sessionStart(&out, &out)
	mustContain(t, "sessionstart", out.String(), "Licensed to Ada Lovelace")
}

func mustRevList(t *testing.T, subs []string, iat int64) string {
	t.Helper()
	l, err := licence.SignRevocations(testKey, iat, subs)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

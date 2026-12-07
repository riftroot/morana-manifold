package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/guard"
	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

// Claude Code hook protocol: PreToolUse answers with a permissionDecision.
// The decision is made here first. With no licence only the free rules apply
// and nothing touches the network. Hosted learned rules are asked of the
// service only for licences that hold guard-hosted, and when the service
// cannot be reached the local verdict stands, with a warning on stderr.
type hookIn struct {
	HookEventName string         `json:"hook_event_name"`
	SessionID     string         `json:"session_id"`
	Cwd           string         `json:"cwd"`
	ToolName      string         `json:"tool_name"`
	ToolInput     map[string]any `json:"tool_input"`
}

type guardResp struct {
	Decision string  `json:"decision"`
	Rule     *string `json:"rule"`
	Reason   string  `json:"reason"`
}

func hookDecision(w io.Writer, decision, reason string) {
	json.NewEncoder(w).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": decision, "permissionDecisionReason": reason}})
}

func hookVerdict(w io.Writer, v guard.Verdict) {
	rule := v.Rule
	if rule == "" {
		rule = "?"
	}
	hookDecision(w, v.Decision, fmt.Sprintf("Morana Manifold Guard [%s]: %s", rule, v.Reason))
}

func cmdHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: morana hook pretooluse|sessionstart")
		return 2
	}
	switch args[0] {
	case "sessionstart":
		sessionStart(stdout, stderr)
		return 0
	case "pretooluse":
		preToolUse(stdin, stdout, stderr)
		return 0
	}
	fmt.Fprintln(stderr, "usage: morana hook pretooluse|sessionstart")
	return 2
}

func preToolUse(stdin io.Reader, stdout, stderr io.Writer) {
	var in hookIn
	if err := json.NewDecoder(io.LimitReader(stdin, 16<<20)).Decode(&in); err != nil {
		hookDecision(stdout, "deny", "Morana Manifold Guard could not read the hook input: "+err.Error())
		return
	}
	c, err := client.NewOffline()
	if err != nil {
		hookDecision(stdout, "deny", "Morana Manifold Guard is misconfigured: "+err.Error())
		return
	}
	e := c.Resolve(time.Now())
	if e.Err != nil && !errors.Is(e.Err, client.ErrNoLicence) {
		fmt.Fprintf(stderr, "Morana Manifold: licence not usable (%v); applying Guard Local\n", e.Err)
	}
	set := guard.Free
	if e.Lifetime() {
		set = guard.Lifetime
	}
	call := guard.Input{ToolName: in.ToolName, ToolInput: in.ToolInput}

	if set == guard.Lifetime {
		dir, err := guard.LockDir()
		if err != nil {
			hookDecision(stdout, "deny", "Morana Manifold Guard cannot find its worktree locks: "+err.Error())
			return
		}
		if v := guard.CheckLock(call, in.Cwd, in.SessionID, dir); v != nil {
			hookVerdict(stdout, *v)
			return
		}
	}
	local := guard.Evaluate(call, set)
	if local.Decision != guard.Allow {
		hookVerdict(stdout, local) // hosted rules can only tighten, so there is nothing to ask
		return
	}
	if !e.Hosted() {
		return // no output: Claude Code's normal permission flow continues
	}

	if err := c.Connect(); err != nil {
		fmt.Fprintf(stderr, "Morana Manifold: hosted guard rules skipped (%v); the local rules decided\n", err)
		return
	}
	c.Licence = e.Token
	c.HTTP.Timeout = 10 * time.Second
	var g guardResp
	if err := c.Do("POST", "/v1/guard", map[string]any{"tool_name": in.ToolName, "tool_input": in.ToolInput}, &g); err != nil {
		fmt.Fprintf(stderr, "Morana Manifold: could not reach your hosted guard rules (%v); the local rules decided\n", err)
		return
	}
	switch g.Decision {
	case guard.Allow:
	case guard.Deny, guard.Ask:
		rule := ""
		if g.Rule != nil {
			rule = *g.Rule
		}
		hookVerdict(stdout, guard.Verdict{Decision: g.Decision, Rule: rule, Reason: g.Reason})
	default:
		hookDecision(stdout, "deny", "Morana Manifold Guard got an unknown decision from your hosted rules: "+g.Decision)
	}
}

// sessionStart prints what Claude Code adds to the session context. With no
// licence it makes no network call at all. With one it checks the revocation
// list, refreshes a licence that ends within 7 days, and applies a signed
// update the licence covers.
func sessionStart(stdout, stderr io.Writer) {
	c, err := client.NewOffline()
	if err != nil {
		fmt.Fprintf(stdout, "Morana Manifold: %v\n", err)
		return
	}
	e := c.Resolve(time.Now())
	if errors.Is(e.Err, client.ErrNoLicence) {
		fmt.Fprintln(stdout, "Morana Manifold Guard Local is active (free): trunk, hooks and secrets are protected. `morana login` adds an account.")
		return
	}
	expired := errors.Is(e.Err, licence.ErrExpired)
	if e.Err != nil && !expired {
		fmt.Fprintf(stdout, "Morana Manifold: licence not usable (%v); Guard Local is active.\n", e.Err)
		return
	}
	if err := c.Connect(); err != nil {
		fmt.Fprintf(stdout, "Morana Manifold: %v\n", err)
		return
	}
	c.Licence, c.Claims = e.Token, e.Claims

	if _, err := fetchRevocations(c); err != nil {
		fmt.Fprintf(stdout, "Morana Manifold: could not update the revocation list: %v\n", err)
	}
	if e = c.Resolve(time.Now()); errors.Is(e.Err, client.ErrRevoked) {
		fmt.Fprintln(stdout, "Morana Manifold: this licence has been revoked; Guard Local (free) is active.")
		return
	}
	if expired || time.Until(time.Unix(e.Claims.Exp, 0)) < refreshWindow {
		err := refreshLicence(c, e.Source, stdout)
		if errors.Is(err, errBackOnLocal) {
			return
		}
		if err != nil {
			fmt.Fprintf(stdout, "Morana Manifold: could not refresh the licence: %v\n", err)
		}
		e = c.Resolve(time.Now())
		if e.Err != nil {
			fmt.Fprintf(stdout, "Morana Manifold: licence not usable (%v); Guard Local is active.\n", e.Err)
			return
		}
		c.Licence, c.Claims = e.Token, e.Claims
	}

	if r, err := handshake(c); err != nil {
		fmt.Fprintf(stdout, "Morana Manifold: could not check for updates: %v\n", err)
	} else if r.Update != nil {
		if err := applyUpdate(c, *r.Update); err != nil {
			fmt.Fprintf(stdout, "Morana Manifold: update to %s not applied: %v\n", r.Update.Version, err)
		} else {
			fmt.Fprintf(stdout, "Morana Manifold: updated %s -> %s\n", Version, r.Update.Version)
		}
	} else if r.UpdateRequired {
		fmt.Fprintf(stdout, "Morana Manifold: %s is below the minimum %s and no update is published for this platform\n", Version, r.Min)
	}

	who := e.Claims.Sub
	if e.Claims.Name != "" {
		who = e.Claims.Name
	}
	fmt.Fprintf(stdout, "Morana Manifold: Licensed to %s. %s is active.\n", who, guardLabel(e))
}

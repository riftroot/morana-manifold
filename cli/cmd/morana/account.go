package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/guard"
	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

// Seams the tests replace: the browser, and the wait between polls.
var (
	openBrowser = defaultOpenBrowser
	pollSleep   = time.Sleep
)

const refreshWindow = 7 * 24 * time.Hour

func defaultOpenBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "linux":
		cmd = exec.Command("xdg-open", u)
	default:
		return fmt.Errorf("no browser opener for %s", runtime.GOOS)
	}
	return cmd.Start()
}

func day(unix int64) string { return time.Unix(unix, 0).UTC().Format("2006-01-02") }

// guardLabel says which guard is active for an entitlement.
func guardLabel(e client.Entitlement) string {
	switch {
	case e.Hosted():
		return "Guard Lifetime plus your account's hosted rules"
	case e.Lifetime():
		return "Guard Lifetime"
	}
	return "Guard Local (free)"
}

func cmdStatus(w io.Writer) error {
	c, err := client.NewOffline()
	if err != nil {
		return err
	}
	e := c.Resolve(time.Now())
	fmt.Fprintf(w, "Morana Manifold %s\n", Version)
	if e.Err != nil {
		if errors.Is(e.Err, client.ErrNoLicence) {
			fmt.Fprintln(w, "No licence installed.")
		} else {
			fmt.Fprintf(w, "Licence problem: %v\n", e.Err)
		}
		fmt.Fprintf(w, "Guard: %s. Guard Local protects trunk, hooks and secrets and needs no account and no network.\n", guardLabel(e))
		fmt.Fprintln(w, "Run `morana login` to sign in.")
		return nil
	}
	cl := e.Claims
	if cl.Name != "" {
		fmt.Fprintf(w, "Licensed to %s\n", cl.Name)
	} else {
		fmt.Fprintf(w, "Licensed to %s\n", cl.Sub)
	}
	plan := cl.Tier
	if cl.Kind != "" {
		plan += " (" + cl.Kind + ")"
	}
	fmt.Fprintf(w, "Plan: %s\n", plan)
	if cl.Team != "" {
		fmt.Fprintf(w, "Team: %s\n", cl.Team)
	}
	fmt.Fprintf(w, "Features: %s\n", strings.Join(cl.Features, ", "))
	fmt.Fprintf(w, "Licence ends: %s\n", day(cl.Exp))
	if cl.UpdatesUntil > 0 {
		fmt.Fprintf(w, "Updates until: %s\n", day(cl.UpdatesUntil))
	}
	fmt.Fprintf(w, "Guard: %s\n", guardLabel(e))
	return nil
}

func cmdLicence(args []string, w io.Writer) error {
	if len(args) > 0 && args[0] == "install" {
		if len(args) != 2 {
			return errors.New("usage: morana licence install <file|->")
		}
		var raw []byte
		var err error
		if args[1] == "-" {
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		} else {
			raw, err = os.ReadFile(args[1])
		}
		if err != nil {
			return err
		}
		c, err := client.NewOffline()
		if err != nil {
			return err
		}
		claims, p, err := client.InstallLicence(c.Pub, string(raw))
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "installed licence for %s (%s) at %s\n", claims.Sub, claims.Tier, p)
		return nil
	}
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	out := map[string]any{"sub": c.Claims.Sub, "tier": c.Claims.Tier, "features": c.Claims.Features,
		"expires": time.Unix(c.Claims.Exp, 0).UTC().Format(time.RFC3339)}
	if c.Claims.Name != "" {
		out["name"] = c.Claims.Name
	}
	if c.Claims.Kind != "" {
		out["kind"] = c.Claims.Kind
	}
	if c.Claims.Team != "" {
		out["team"] = c.Claims.Team
	}
	if c.Claims.UpdatesUntil > 0 {
		out["updates_until"] = time.Unix(c.Claims.UpdatesUntil, 0).UTC().Format(time.RFC3339)
	}
	return printJSON(out)
}

type deviceStart struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
}

type devicePoll struct {
	Status  string `json:"status"`
	Licence string `json:"licence"`
}

// signInURL is the page the buyer confirms on, with the code filled in.
func signInURL(d deviceStart) (string, error) {
	u, err := url.Parse(d.VerificationURI)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("the service sent a sign-in address that is not a web page: %q", d.VerificationURI)
	}
	q := u.Query()
	q.Set("code", d.UserCode)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// cmdLogin is the device flow: print the address and code, open the browser
// when it can, poll at the service's interval, store the licence it returns.
func cmdLogin(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	noBrowser := fs.Bool("no-browser", false, "print the address but do not open it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := client.New()
	if err != nil {
		return err
	}
	var d deviceStart
	if err := c.Do("POST", "/v1/device/start", map[string]string{}, &d); err != nil {
		return err
	}
	if d.DeviceCode == "" || d.UserCode == "" {
		return errors.New("the service sent no device code")
	}
	page, err := signInURL(d)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Open this page to sign in:\n  %s\nYour code: %s\nPaste the licence key from your purchase email and confirm. Waiting...\n", page, d.UserCode)
	if !*noBrowser && os.Getenv("MORANA_NO_BROWSER") == "" {
		if err := openBrowser(page); err != nil {
			fmt.Fprintf(stderr, "morana login: could not open a browser (%v); use the address above\n", err)
		}
	}
	interval := time.Duration(d.Interval) * time.Second
	if interval < time.Second {
		interval = 5 * time.Second
	}
	lifetime := time.Duration(d.ExpiresIn) * time.Second
	if lifetime <= 0 {
		lifetime = 10 * time.Minute
	}
	deadline := time.Now().Add(lifetime)
	failures := 0
	for time.Now().Before(deadline) {
		pollSleep(interval)
		var p devicePoll
		if err := c.Do("POST", "/v1/device/poll", map[string]string{"device_code": d.DeviceCode}, &p); err != nil {
			if failures++; failures >= 3 {
				return fmt.Errorf("sign-in polling failed %d times in a row: %w", failures, err)
			}
			fmt.Fprintf(stderr, "morana login: poll failed (%v); retrying\n", err)
			continue
		}
		failures = 0
		switch p.Status {
		case "pending":
		case "ok":
			claims, path, err := client.InstallLicence(c.Pub, p.Licence)
			if err != nil {
				return err
			}
			who := claims.Sub
			if claims.Name != "" {
				who = claims.Name
			}
			fmt.Fprintf(stdout, "Signed in. Licensed to %s (%s). Licence stored at %s\n", who, claims.Tier, path)
			if os.Getenv("MORANA_LICENCE") != "" {
				fmt.Fprintln(stderr, "morana login: MORANA_LICENCE is set and overrides the stored licence; unset it to use the one just stored")
			}
			return nil
		case "expired":
			return errors.New("the sign-in code expired; run `morana login` again")
		case "denied":
			return errors.New("the sign-in was denied")
		default:
			return fmt.Errorf("the service sent an unknown sign-in status %q", p.Status)
		}
	}
	return errors.New("timed out waiting for the sign-in to be confirmed; run `morana login` again")
}

// errBackOnLocal marks a refresh that ended the paid licence.
var errBackOnLocal = errors.New("the plan has ended")

// refreshLicence swaps the stored licence for the account's current one. On
// 402 or 403 the stored licence is deleted and the machine is back on Guard Local.
func refreshLicence(c *client.Client, src client.Source, w io.Writer) error {
	var r struct {
		Licence string `json:"licence"`
	}
	err := c.Do("POST", "/v1/licence/refresh", map[string]string{}, &r)
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && (apiErr.Status == 402 || apiErr.Status == 403) {
		why := "Your plan has ended."
		if apiErr.Status == 403 {
			why = "This licence has been revoked."
		}
		if src == client.SourceEnv {
			fmt.Fprintf(w, "%s MORANA_LICENCE is set in the environment; unset it to go back to Guard Local.\n", why)
			return errBackOnLocal
		}
		if _, rerr := client.RemoveLicence(); rerr != nil {
			return fmt.Errorf("%s The stored licence could not be removed: %w", why, rerr)
		}
		fmt.Fprintf(w, "%s The stored licence was removed and this machine is back on Guard Local (free).\n", why)
		return errBackOnLocal
	}
	if err != nil {
		return err
	}
	claims, p, err := client.InstallLicence(c.Pub, r.Licence)
	if err != nil {
		return fmt.Errorf("the service sent a licence that does not verify: %w", err)
	}
	if src == client.SourceEnv {
		return fmt.Errorf("refreshed to a licence ending %s and stored it at %s, but MORANA_LICENCE overrides it; update or unset that variable", day(claims.Exp), p)
	}
	fmt.Fprintf(w, "Licence refreshed: %s, ends %s.\n", claims.Tier, day(claims.Exp))
	return nil
}

// fetchRevocations caches the signed revocation list. A list that does not
// verify is an error, never trusted.
func fetchRevocations(c *client.Client) (licence.Revocations, error) {
	var r struct {
		List string `json:"list"`
	}
	if err := c.Do("GET", "/v1/revocations", nil, &r); err != nil {
		return licence.Revocations{}, err
	}
	return client.SaveRevocations(c.Pub, r.List)
}

func cmdRefresh(stdout, stderr io.Writer) error {
	c, src, err := client.NewForRefresh()
	if err != nil {
		return err
	}
	if _, err := fetchRevocations(c); err != nil {
		fmt.Fprintf(stderr, "morana refresh: could not update the revocation list: %v\n", err)
	}
	if err := refreshLicence(c, src, stdout); err != nil && !errors.Is(err, errBackOnLocal) {
		return err
	}
	return nil
}

func cmdPortal(w io.Writer) error {
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	var r struct {
		URL string `json:"url"`
	}
	if err := c.Do("GET", "/v1/portal", nil, &r); err != nil {
		return err
	}
	if r.URL == "" {
		return errors.New("the service sent no portal link")
	}
	fmt.Fprintln(w, r.URL)
	return nil
}

func cmdCredits(w io.Writer) error {
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	var r struct {
		Balance *int `json:"balance"`
	}
	if err := c.Do("GET", "/v1/credits", nil, &r); err != nil {
		return err
	}
	if r.Balance == nil {
		return errors.New("the service sent no balance")
	}
	fmt.Fprintf(w, "Research credits: %d\n", *r.Balance)
	return nil
}

func sessionID() string {
	for _, k := range []string{"MORANA_SESSION", "CLAUDE_SESSION_ID"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func worktreeDefault() string {
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	wd, _ := os.Getwd()
	return wd
}

func cmdGuard(args []string, w io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: morana guard prove | lock | unlock")
	}
	c, err := client.NewOffline()
	if err != nil {
		return err
	}
	e := c.Resolve(time.Now())
	set := guard.Free
	if e.Lifetime() {
		set = guard.Lifetime
	}
	if args[0] == "prove" {
		if e.Err != nil && !errors.Is(e.Err, client.ErrNoLicence) {
			fmt.Fprintf(os.Stderr, "morana guard: licence not usable (%v); proving Guard Local\n", e.Err)
		}
		return guard.Prove(set, w)
	}
	if args[0] != "lock" && args[0] != "unlock" {
		return errors.New("usage: morana guard prove | lock | unlock")
	}
	if set != guard.Lifetime {
		return errors.New("worktree locks are part of Guard Lifetime; see `morana status`")
	}
	fs := flag.NewFlagSet("guard "+args[0], flag.ContinueOnError)
	session := fs.String("session", sessionID(), "session id (default: MORANA_SESSION or CLAUDE_SESSION_ID)")
	worktree := fs.String("worktree", "", "worktree to lock (default: this git worktree)")
	force := fs.Bool("force", false, "take or release a lock another session holds")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *worktree == "" {
		*worktree = worktreeDefault()
	}
	dir, err := guard.LockDir()
	if err != nil {
		return err
	}
	if args[0] == "lock" {
		l, err := guard.Acquire(dir, *worktree, *session, *force)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "locked %s for session %s\n", l.Worktree, l.Session)
		return nil
	}
	if err := guard.Release(dir, *worktree, *session, *force); err != nil {
		return err
	}
	fmt.Fprintf(w, "unlocked %s\n", *worktree)
	return nil
}

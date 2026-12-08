// morana is the Morana Manifold command line: Guard Local runs here with no
// account and no network; the account-backed features (hosted guard,
// research, queue, lessons, land checks) call the Morana Manifold service.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/update"
)

// Version is stamped at release with -ldflags "-X main.Version=x.y.z".
var Version = "0.1.0"

// adapterName is the handshake id the service keys its version policy on.
// Copies installed before the rename announce themselves as conductor-cli, and
// the service keeps answering that id so they still get their update.
const adapterName = "morana-cli"

func platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

func main() {
	client.UserAgent = "morana/" + Version + " (" + runtime.GOOS + " " + runtime.GOARCH + ")"
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(2)
	}
	var err error
	args := os.Args[2:]
	switch os.Args[1] {
	case "version":
		fmt.Println(Version)
	case "status":
		err = cmdStatus(os.Stdout)
	case "licence":
		err = cmdLicence(args, os.Stdout)
	case "login":
		err = cmdLogin(args, os.Stdout, os.Stderr)
	case "refresh":
		err = cmdRefresh(os.Stdout, os.Stderr)
	case "portal":
		err = cmdPortal(os.Stdout)
	case "credits":
		err = cmdCredits(os.Stdout)
	case "guard":
		err = cmdGuard(args, os.Stdout)
	case "handshake":
		err = cmdHandshake(args)
	case "update":
		err = cmdHandshake(append([]string{"--self-update"}, args...))
	case "hook":
		os.Exit(cmdHook(args, os.Stdin, os.Stdout, os.Stderr))
	case "research":
		err = cmdResearch(args)
	case "queue":
		err = cmdQueue(args)
	case "lessons":
		err = cmdLessons(args)
	case "land":
		err = cmdLand(args)
	case "help", "-h", "--help":
		usage(os.Stdout)
	default:
		usage(os.Stderr)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "morana %s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `morana: the Morana Manifold command line

  morana status                         who is licensed and which guard rules are active (offline)
  morana login                          sign in on this machine (opens your browser)
  morana refresh                        fetch the current licence for your account
  morana portal                         print your billing portal link
  morana credits                        show your research credits
  morana licence [show]                 verify the installed licence offline
  morana licence install <file|->       install a licence (0600, user config dir)
  morana guard install                  check Guard Local and offer the optional free registration
  morana guard prove                    run every local guard rule against its known-bad call
  morana guard lock|unlock [--session S] [--worktree DIR] [--force]   claim a worktree for one session
  morana update                         apply a signed update your licence covers
  morana hook pretooluse|sessionstart   Claude Code hook entry points (JSON on stdin)
  morana research "<question>"          ask the research route
  morana queue add "<title>" [--body B] | list [--status S] | next | done <id> --proof "<proof>"
  morana lessons add --title T --body B [--tags a,b] | search "<q>"
  morana land --test "<cmd>" [--message S] [--task ID] [--trailer "K: V"]... [--trunk T] [--dry-run]
  morana version

Guard Local is free and needs no account and no network. env: MORANA_LICENCE
`)
}

type handshakeResp struct {
	OK             bool            `json:"ok"`
	CoreVersion    string          `json:"core_version"`
	Min            string          `json:"min"`
	Latest         string          `json:"latest"`
	UpdateRequired bool            `json:"update_required"`
	Update         *update.Release `json:"update"`
}

func handshake(c *client.Client) (handshakeResp, error) {
	var r handshakeResp
	err := c.Do("POST", "/v1/handshake", map[string]string{"adapter": adapterName, "version": Version, "platform": platform()}, &r)
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 426 {
		return r, nil
	}
	return r, err
}

// updatesUntil is the licence's update window end, 0 when there is no limit.
// An expired licence keeps its window; a forged or revoked one has none.
func updatesUntil(c *client.Client) int64 {
	e := c.Resolve(time.Now())
	if e.Token == "" || errors.Is(e.Err, client.ErrRevoked) {
		return 0
	}
	return e.Claims.UpdatesUntil
}

// applyUpdate downloads and installs a release if the licence covers it.
func applyUpdate(c *client.Client, r update.Release) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return update.Apply(c.Pub, r, c.HTTP, exe, Version, platform(), updatesUntil(c))
}

func cmdHandshake(args []string) error {
	fs := flag.NewFlagSet("handshake", flag.ContinueOnError)
	apply := fs.Bool("self-update", false, "apply an offered update")
	quiet := fs.Bool("quiet", false, "print only when action is needed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := client.New()
	if err != nil {
		return err
	}
	r, err := handshake(c)
	if err != nil {
		return err
	}
	if r.Update != nil && *apply {
		if err := applyUpdate(c, *r.Update); err != nil {
			return err
		}
		fmt.Printf("morana updated %s -> %s\n", Version, r.Update.Version)
		return nil
	}
	if r.UpdateRequired {
		return fmt.Errorf("morana %s is below the minimum %s; run `morana update`", Version, r.Min)
	}
	if !*quiet || r.Update != nil {
		note := ""
		if r.Update != nil {
			note = " (update available: morana update)"
		}
		fmt.Printf("morana %s, latest %s%s\n", Version, r.Latest, note)
	}
	return nil
}

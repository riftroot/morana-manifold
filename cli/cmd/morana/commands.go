package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/land"
)

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdResearch(args []string) error {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return errors.New(`usage: morana research "<question>"`)
	}
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	var r struct {
		Model  string `json:"model"`
		Answer string `json:"answer"`
	}
	if err := c.Do("POST", "/v1/research", map[string]string{"question": args[0]}, &r); err != nil {
		return err
	}
	fmt.Printf("%s\n\n-- %s\n", strings.TrimSpace(r.Answer), r.Model)
	return nil
}

var remoteRE = regexp.MustCompile(`[:/]([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// repoSlug is the queue's scope: one machine, one repo, keyed by origin.
func repoSlug() (string, error) {
	out, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", fmt.Errorf("the queue is per repo: run inside a git repo with an origin remote (%v)", err)
	}
	m := remoteRE.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return "", fmt.Errorf("cannot read owner/name from origin %q", strings.TrimSpace(string(out)))
	}
	return m[1] + "/" + m[2], nil
}

func cmdQueue(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: morana queue add|list|next|done")
	}
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	repo, err := repoSlug()
	if err != nil {
		return err
	}
	var out map[string]any
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("queue add", flag.ContinueOnError)
		body := fs.String("body", "", "")
		if len(args) < 2 {
			return errors.New(`usage: morana queue add "<title>" [--body B]`)
		}
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		err = c.Do("POST", "/v1/queue", map[string]string{"repo": repo, "title": args[1], "body": *body}, &out)
	case "list":
		fs := flag.NewFlagSet("queue list", flag.ContinueOnError)
		status := fs.String("status", "", "open|claimed|done")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		q := url.Values{"repo": {repo}}
		if *status != "" {
			q.Set("status", *status)
		}
		err = c.Do("GET", "/v1/queue?"+q.Encode(), nil, &out)
	case "next":
		err = c.Do("POST", "/v1/queue/next", map[string]string{"repo": repo}, &out)
	case "done":
		fs := flag.NewFlagSet("queue done", flag.ContinueOnError)
		proof := fs.String("proof", "", "what shows it is done (sha, test output, URL)")
		if len(args) < 2 {
			return errors.New(`usage: morana queue done <id> --proof "<proof>"`)
		}
		id, perr := strconv.Atoi(args[1])
		if perr != nil {
			return fmt.Errorf("id %q is not a number", args[1])
		}
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		err = c.Do("POST", fmt.Sprintf("/v1/queue/%d/done", id), map[string]string{"repo": repo, "proof": *proof}, &out)
	default:
		return errors.New("usage: morana queue add|list|next|done")
	}
	if err != nil {
		return err
	}
	return printJSON(out)
}

func cmdLessons(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: morana lessons add|search")
	}
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	var out map[string]any
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("lessons add", flag.ContinueOnError)
		title := fs.String("title", "", "")
		body := fs.String("body", "", "")
		tags := fs.String("tags", "", "comma list")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		t := []string{}
		if *tags != "" {
			t = strings.Split(*tags, ",")
		}
		err = c.Do("POST", "/v1/lessons", map[string]any{"title": *title, "body": *body, "tags": t}, &out)
	case "search":
		q := ""
		if len(args) > 1 {
			q = args[1]
		}
		err = c.Do("GET", "/v1/lessons?q="+url.QueryEscape(q), nil, &out)
	default:
		return errors.New("usage: morana lessons add|search")
	}
	if err != nil {
		return err
	}
	return printJSON(out)
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func cmdLand(args []string) error {
	fs := flag.NewFlagSet("land", flag.ContinueOnError)
	test := fs.String("test", "", "test command (run with sh -c in the repo root)")
	message := fs.String("message", "", "subject of the landed commit (default: the oldest commit's)")
	task := fs.Int("task", 0, "queue item this land closes")
	trunk := fs.String("trunk", "", "trunk branch (default: origin's HEAD)")
	dry := fs.Bool("dry-run", false, "check only; change nothing")
	var trailers multi
	fs.Var(&trailers, "trailer", `"Key: value" trailer (repeatable)`)
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := client.NewLicensed()
	if err != nil {
		return err
	}
	if *task > 0 {
		trailers = append(trailers, fmt.Sprintf("Morana-Task: %d", *task))
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("not in a git repo: %w", err)
	}
	check := func(f land.Facts) (land.Verdict, error) {
		var v land.Verdict
		err := c.Do("POST", "/v1/land/check", f, &v)
		return v, err
	}
	res, err := land.Run(land.Options{Dir: strings.TrimSpace(string(top)), Trunk: *trunk, Message: *message, Trailers: trailers, TestCmd: *test, DryRun: *dry, Log: os.Stderr}, check)
	if err != nil {
		return err
	}
	if *dry {
		fmt.Printf("dry run: %s would land as %s on %s\n", res.Branch, res.SHA, res.Trunk)
		return nil
	}
	fmt.Printf("landed %s on %s\n", res.SHA, res.Trunk)
	if *task > 0 {
		repo, err := repoSlug()
		if err != nil {
			return fmt.Errorf("landed, but closing task %d failed: %w", *task, err)
		}
		if err := c.Do("POST", fmt.Sprintf("/v1/queue/%d/done", *task), map[string]string{"repo": repo, "proof": fmt.Sprintf("landed %s on %s", res.SHA, res.Trunk)}, nil); err != nil {
			return fmt.Errorf("landed, but closing task %d failed: %w", *task, err)
		}
		fmt.Printf("closed task %d\n", *task)
	}
	return nil
}

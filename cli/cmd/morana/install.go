package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/guard"
)

// `morana guard install` checks the rules, says how to switch Guard on, and
// offers the optional free registration once. Nothing here needs an answer or a
// network: registering is a web page the person may open.

const registerQuestion = "Register for a free key and update notices? [y/N] "

// registrationFile holds the answer ("yes" or "no") so it is asked only once.
const registrationFile = "registration"

var (
	installIn   io.Reader = os.Stdin
	interactive           = func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stdout) }
)

// isTerminal: a character device that is not the null device.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(st, null)
}

func guardInstall(w io.Writer) error {
	if err := guard.Prove(w); err != nil {
		return err
	}
	c, err := client.New() // for the service address; opens no connection
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "\nGuard Local is ready. It runs in Claude Code through the Morana Manifold plugin: %s/install\n", c.BaseURL)
	return offerRegistration(w, c.BaseURL+"/checkout/guard-free")
}

func offerRegistration(w io.Writer, page string) error {
	dir, err := client.ConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, registrationFile)
	_, err = os.Stat(path)
	if err == nil {
		return nil // answered before
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !interactive() {
		return nil // nobody to ask, so nothing to remember
	}
	fmt.Fprint(w, registerQuestion)
	line, err := bufio.NewReader(installIn).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading the answer: %w", err)
	}
	answer := "no"
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		answer = "yes"
		fmt.Fprintf(w, "Register here (free, no card): %s\n", page)
		if os.Getenv("MORANA_NO_BROWSER") == "" {
			if err := openBrowser(page); err != nil {
				fmt.Fprintf(os.Stderr, "morana guard install: could not open a browser (%v); use the address above\n", err)
			}
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("remembering the answer: %w", err)
	}
	if err := os.WriteFile(path, []byte(answer+"\n"), 0o600); err != nil {
		return fmt.Errorf("remembering the answer: %w", err)
	}
	return nil
}

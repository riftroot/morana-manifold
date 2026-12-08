package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// install runs `guard install` as a person (tty) or a script would, and returns
// the output, the pages it tried to open and the remembered answer.
func install(t *testing.T, tty bool, typed string) (out string, opened []string, remembered string) {
	t.Helper()
	oldIn, oldTTY, oldOpen := installIn, interactive, openBrowser
	defer func() { installIn, interactive, openBrowser = oldIn, oldTTY, oldOpen }()
	installIn = strings.NewReader(typed)
	interactive = func() bool { return tty }
	openBrowser = func(u string) error { opened = append(opened, u); return nil }
	var w bytes.Buffer
	if err := cmdGuard([]string{"install"}, &w); err != nil {
		t.Fatalf("install: %v\n%s", err, w.String())
	}
	b, err := os.ReadFile(filepath.Join(os.Getenv("MORANA_CONFIG_DIR"), registrationFile))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return w.String(), opened, strings.TrimSpace(string(b))
}

func TestInstallAsksOnATerminalAndRemembers(t *testing.T) {
	for typed, want := range map[string]string{"y\n": "yes", "YES\n": "yes", "\n": "no", "n\n": "no", "maybe\n": "no", "": "no"} {
		env(t)
		noDial(t)
		t.Setenv("MORANA_NO_BROWSER", "")
		out, opened, got := install(t, true, typed)
		page := os.Getenv("MORANA_CORE_URL") + "/checkout/guard-free"
		if !strings.Contains(out, registerQuestion) || got != want {
			t.Errorf("%q: remembered %q, want %q\n%s", typed, got, want, out)
		}
		if yes := want == "yes"; strings.Contains(out, page) != yes || (len(opened) == 1 && opened[0] == page) != yes || (!yes && len(opened) != 0) {
			t.Errorf("%q: opened %v, output:\n%s", typed, opened, out)
		}
		// Never asked again, whatever was answered, even if "y" is waiting on stdin.
		again, openedAgain, still := install(t, true, "y\n")
		if strings.Contains(again, registerQuestion) || len(openedAgain) != 0 || still != want {
			t.Errorf("%q: asked again (%q):\n%s", typed, still, again)
		}
	}
}

func TestInstallWithoutATerminalDoesNotAsk(t *testing.T) {
	env(t)
	noDial(t)
	out, opened, got := install(t, false, "y\n")
	if strings.Contains(out, registerQuestion) || len(opened) != 0 || got != "" {
		t.Fatalf("a script was asked: remembered %q, opened %v\n%s", got, opened, out)
	}
	if !strings.Contains(out, "Guard Local is ready") {
		t.Fatalf("install did not finish:\n%s", out)
	}
	// Nothing was remembered, so a person is still asked later.
	if out, _, _ := install(t, true, "\n"); !strings.Contains(out, registerQuestion) {
		t.Fatal("the later interactive install did not ask")
	}
}

func TestInstallPrintsThePageWithNoBrowser(t *testing.T) {
	env(t) // sets MORANA_NO_BROWSER
	noDial(t)
	out, opened, _ := install(t, true, "y\n")
	if len(opened) != 0 || !strings.Contains(out, "/checkout/guard-free") {
		t.Fatalf("opened %v:\n%s", opened, out)
	}
}

func TestIsTerminalRefusesFilesPipesAndNull(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	file, err := os.CreateTemp(t.TempDir(), "in")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for name, f := range map[string]*os.File{"null": null, "pipe": r, "file": file} {
		if isTerminal(f) {
			t.Errorf("%s was taken for a terminal", name)
		}
	}
}

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"keymgr/internal/config"
	"keymgr/internal/vault"
)

const testPassword = "correct horse battery"

func prepareVault(t *testing.T) config.Paths {
	t.Helper()
	home := t.TempDir()
	t.Setenv("KEYMGR_HOME", home)
	paths, err := config.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	v, err := vault.Create(paths.Vault, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("MY_KEY", "super-secret", "work", "demo"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("OTHER", "second", "", ""); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	return paths
}

func TestListShowsNamesNotValues(t *testing.T) {
	prepareVault(t)
	var out, errb bytes.Buffer
	code := run([]string{"list", "--json"}, strings.NewReader(testPassword+"\n"), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "MY_KEY") {
		t.Fatalf("list output %q", out.String())
	}
	if strings.Contains(out.String(), "super-secret") {
		t.Fatal("list printed a secret")
	}
}

func TestGetRefusesWithoutReveal(t *testing.T) {
	prepareVault(t)
	var out, errb bytes.Buffer
	code := run([]string{"get", "MY_KEY"}, strings.NewReader(testPassword+"\n"), &out, &errb)
	if code != 2 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if strings.Contains(out.String()+errb.String(), "super-secret") {
		t.Fatal("refused get printed the secret")
	}
}

func TestRunInjectsIntoChild(t *testing.T) {
	prepareVault(t)
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")

	var out, errb bytes.Buffer
	code := run(
		[]string{"run", "MY_KEY", "--", os.Args[0], "-test.run=TestHelperProcess"},
		strings.NewReader(testPassword+"\n"), &out, &errb,
	)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != "MY_KEY:12" {
		t.Fatalf("child saw %q", got)
	}
	if strings.Contains(out.String(), "super-secret") {
		t.Fatal("the secret reached the output")
	}
}

func TestRunWithSeveralKeys(t *testing.T) {
	prepareVault(t)
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")

	var out, errb bytes.Buffer
	code := run(
		[]string{"run", "--with", "MY_KEY", "--with", "OTHER=OTHER_VAR", "--",
			os.Args[0], "-test.run=TestHelperProcess"},
		strings.NewReader(testPassword+"\n"), &out, &errb,
	)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != "MY_KEY:12 OTHER_VAR:6" {
		t.Fatalf("child saw %q", got)
	}
}

func TestMissingKeyIsAnError(t *testing.T) {
	prepareVault(t)
	var out, errb bytes.Buffer
	code := run([]string{"run", "NOPE", "--", "true"}, strings.NewReader(testPassword+"\n"), &out, &errb)
	if code == 0 || !strings.Contains(errb.String(), "NOPE") {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
}

func TestParseRun(t *testing.T) {
	bindings, command, err := parseRun([]string{"openai-prod", "--env", "OPENAI_KEY", "--", "node", "a.js"})
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].name != "openai-prod" || bindings[0].env != "OPENAI_KEY" {
		t.Fatalf("bindings %+v", bindings)
	}
	if strings.Join(command, " ") != "node a.js" {
		t.Fatalf("command %v", command)
	}
	bindings, _, err = parseRun([]string{"--with", "a", "--with", "b=B_VAR", "--", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if bindings[0].env != "A" || bindings[1].env != "B_VAR" {
		t.Fatalf("bindings %+v", bindings)
	}
	if _, _, err := parseRun([]string{"A"}); err == nil {
		t.Fatal("accepted a missing --")
	}
	if _, _, err := parseRun([]string{"--", "x"}); err == nil {
		t.Fatal("accepted no keys")
	}
}

func TestDeriveEnv(t *testing.T) {
	cases := map[string]string{
		"openai-prod":  "OPENAI_PROD",
		"a.b_c":        "A_B_C",
		"9lives":       "K_9LIVES",
		"中文":           "SECRET",
		"GITHUB_TOKEN": "GITHUB_TOKEN",
	}
	for in, want := range cases {
		if got := deriveEnv(in); got != want {
			t.Errorf("deriveEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStatusWithoutVault(t *testing.T) {
	t.Setenv("KEYMGR_HOME", filepath.Join(t.TempDir(), "empty"))
	var out, errb bytes.Buffer
	if code := run([]string{"status"}, nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "不存在") {
		t.Fatalf("status %q", out.String())
	}
}

// TestHelperProcess is run as a child by TestRunInjectsIntoChild. It only
// prints the shape of the environment, never a value.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	var parts []string
	if v, ok := os.LookupEnv("MY_KEY"); ok {
		parts = append(parts, "MY_KEY:"+strconv.Itoa(len(v)))
	}
	if v, ok := os.LookupEnv("OTHER_VAR"); ok {
		parts = append(parts, "OTHER_VAR:"+strconv.Itoa(len(v)))
	}
	fmt.Print(strings.Join(parts, " "))
	os.Exit(0)
}

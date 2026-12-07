package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"keymgr/internal/broker"
	"keymgr/internal/vault"
)

type liveProvider struct{ v *vault.Vault }

func (p liveProvider) Secret(name string) (string, bool) { return p.v.Get(name) }
func (p liveProvider) List() []vault.Meta                { return p.v.List() }

// TestRunThroughBroker uses the same path the desktop app serves: the CLI
// asks the loopback broker, and never reads the vault or a password.
func TestRunThroughBroker(t *testing.T) {
	paths := prepareVault(t)
	v, err := vault.Open(paths.Vault, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Lock)
	srv, err := broker.Start(paths.Broker, liveProvider{v}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)

	var out, errb bytes.Buffer
	code := run([]string{"list", "--json"}, strings.NewReader(""), &out, &errb)
	if code != 0 || !strings.Contains(out.String(), "MY_KEY") {
		t.Fatalf("list exit %d, out %q, err %q", code, out.String(), errb.String())
	}
	if strings.Contains(out.String(), "super-secret") {
		t.Fatal("list printed a secret")
	}

	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	out.Reset()
	errb.Reset()
	code = run(
		[]string{"run", "MY_KEY", "--", os.Args[0], "-test.run=TestHelperProcess"},
		strings.NewReader(""), &out, &errb,
	)
	if code != 0 {
		t.Fatalf("run exit %d, stderr %q", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != "MY_KEY:12" {
		t.Fatalf("child saw %q", got)
	}
}

package broker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"keymgr/internal/vault"
)

type fakeProvider struct {
	secrets map[string]string
	asked   []string
}

func (f *fakeProvider) Secret(name string) (string, bool) {
	f.asked = append(f.asked, name)
	v, ok := f.secrets[name]
	return v, ok
}

func (f *fakeProvider) List() []vault.Meta {
	return []vault.Meta{{Name: "A"}, {Name: "B"}}
}

func TestServerServesGetAndList(t *testing.T) {
	infoPath := filepath.Join(t.TempDir(), "broker.json")
	p := &fakeProvider{secrets: map[string]string{"A": "one"}}
	var accessed []string
	srv, err := Start(infoPath, p, func(op, name string) {
		accessed = append(accessed, op+" "+name)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	if _, ok := Status(infoPath); !ok {
		t.Fatal("Status did not see the server")
	}
	got, err := Get(infoPath, "A")
	if err != nil || got != "one" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if _, err := Get(infoPath, "missing"); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Get missing = %v", err)
	}
	metas, err := List(infoPath)
	if err != nil || len(metas) != 2 {
		t.Fatalf("List = %+v, %v", metas, err)
	}
	if len(p.asked) != 2 {
		t.Fatalf("provider asked %v", p.asked)
	}
	if len(accessed) != 2 || accessed[0] != "get A" || accessed[1] != "list " {
		t.Fatalf("onAccess saw %v", accessed)
	}
}

func TestWrongTokenDenied(t *testing.T) {
	infoPath := filepath.Join(t.TempDir(), "broker.json")
	srv, err := Start(infoPath, &fakeProvider{secrets: map[string]string{"A": "one"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	info, err := readInfo(infoPath)
	if err != nil {
		t.Fatal(err)
	}
	info.Token = "not-the-token"
	raw := []byte(`{"addr":"` + info.Addr + `","token":"not-the-token"}`)
	if err := os.WriteFile(infoPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Get(infoPath, "A"); !errors.Is(err, ErrDenied) {
		t.Fatalf("Get with a forged token = %v", err)
	}
}

func TestStopRemovesInfo(t *testing.T) {
	infoPath := filepath.Join(t.TempDir(), "broker.json")
	srv, err := Start(infoPath, &fakeProvider{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.Stop()
	if _, err := os.Stat(infoPath); !os.IsNotExist(err) {
		t.Fatalf("info file still there: %v", err)
	}
	if _, ok := Status(infoPath); ok {
		t.Fatal("Status saw a stopped server")
	}
}

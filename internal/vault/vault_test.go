package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const password = "correct horse battery"

func TestCreatePutOpenDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")

	v, err := Create(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("OPENAI_API_KEY", "sk-live-123", "demo"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("DB_URL", "postgres://user:pw@host/db", ""); err != nil {
		t.Fatal(err)
	}
	if got, ok := v.Get("OPENAI_API_KEY"); !ok || got != "sk-live-123" {
		t.Fatalf("Get = %q, %v", got, ok)
	}

	// Nothing readable on disk.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, plain := range []string{"sk-live-123", "OPENAI_API_KEY", "postgres"} {
		if bytes.Contains(raw, []byte(plain)) {
			t.Fatalf("vault file contains plaintext %q", plain)
		}
	}

	v.Lock()
	if !v.Locked() {
		t.Fatal("Lock left the vault unlocked")
	}
	if _, ok := v.Get("OPENAI_API_KEY"); ok {
		t.Fatal("a locked vault returned a secret")
	}

	again, err := Open(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Get("DB_URL"); !ok || !strings.Contains(got, "postgres") {
		t.Fatalf("reopened Get = %q, %v", got, ok)
	}
	list := again.List()
	if len(list) != 2 || list[0].Name != "DB_URL" || list[1].Name != "OPENAI_API_KEY" {
		t.Fatalf("List = %+v", list)
	}
	if err := again.Delete("DB_URL"); err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Get("DB_URL"); ok {
		t.Fatal("deleted secret still there")
	}
}

func TestWrongPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	if _, err := Create(path, password); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, "not the password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("Open with a wrong password = %v", err)
	}
}

func TestCreateRefusesExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	if _, err := Create(path, password); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(path, password); !errors.Is(err, ErrExists) {
		t.Fatalf("second Create = %v", err)
	}
}

func TestShortPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	if _, err := Create(path, "short"); err == nil {
		t.Fatal("Create accepted a short password")
	}
}

func TestUpdateRenamesAndEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	v, err := Create(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("OLD", "value-1", "note-1"); err != nil {
		t.Fatal(err)
	}

	if err := v.Update("OLD", "NEW", "value-2", "note-2"); err != nil {
		t.Fatal(err)
	}
	if got, ok := v.Get("NEW"); !ok || got != "value-2" {
		t.Fatalf("Get NEW = %q, %v", got, ok)
	}
	if _, ok := v.Get("OLD"); ok {
		t.Fatal("old name still resolves")
	}
	metas := v.List()
	if len(metas) != 1 || metas[0].Name != "NEW" || metas[0].Note != "note-2" {
		t.Fatalf("List = %+v", metas)
	}

	if err := v.Put("OTHER", "x", ""); err != nil {
		t.Fatal(err)
	}
	if err := v.Update("OTHER", "NEW", "y", ""); !errors.Is(err, ErrNameExists) {
		t.Fatalf("rename onto existing name = %v", err)
	}
	if err := v.Update("missing", "D", "y", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing = %v", err)
	}
	if err := v.Update("NEW", "bad name", "y", ""); !errors.Is(err, ErrBadName) {
		t.Fatalf("rename to bad name = %v", err)
	}
	if got, ok := v.Get("NEW"); !ok || got != "value-2" {
		t.Fatalf("failed updates changed the entry: %q, %v", got, ok)
	}
}

func TestValidateName(t *testing.T) {
	for _, name := range []string{"OPENAI_API_KEY", "github.token", "中文密钥", "a-b_c"} {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", "has space", "line\nbreak", strings.Repeat("x", 129)} {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) accepted it", name)
		}
	}
}

package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const password = "correct horse battery"

func TestCreatePutOpenDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")

	v, err := Create(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("OPENAI_API_KEY", "sk-live-123", "ai", "demo"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("DB_URL", "postgres://user:pw@host/db", "", ""); err != nil {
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
	if err := v.Put("OLD", "value-1", "old-group", "note-1"); err != nil {
		t.Fatal(err)
	}

	if err := v.Update("OLD", "NEW", "value-2", "new-group", "note-2"); err != nil {
		t.Fatal(err)
	}
	if got, ok := v.Get("NEW"); !ok || got != "value-2" {
		t.Fatalf("Get NEW = %q, %v", got, ok)
	}
	if _, ok := v.Get("OLD"); ok {
		t.Fatal("old name still resolves")
	}
	metas := v.List()
	if len(metas) != 1 || metas[0].Name != "NEW" || metas[0].Group != "new-group" || metas[0].Note != "note-2" {
		t.Fatalf("List = %+v", metas)
	}

	if err := v.Put("OTHER", "x", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := v.Update("OTHER", "NEW", "y", "", ""); !errors.Is(err, ErrNameExists) {
		t.Fatalf("rename onto existing name = %v", err)
	}
	if err := v.Update("missing", "D", "y", "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing = %v", err)
	}
	if err := v.Update("NEW", "bad name", "y", "", ""); !errors.Is(err, ErrBadName) {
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

func TestGroupsPersistIncludingEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	v, err := Create(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("KEY", "value", "工作", ""); err != nil {
		t.Fatal(err)
	}
	if err := v.AddGroup("空分组", "#2563EB"); err != nil {
		t.Fatal(err)
	}
	if err := v.AddGroup("空分组", ""); err != nil {
		t.Fatal(err)
	}
	if err := v.AddGroup("   ", ""); !errors.Is(err, ErrBadGroup) {
		t.Fatalf("blank group = %v", err)
	}
	if err := v.AddGroup("bad", "blue"); !errors.Is(err, ErrBadColor) {
		t.Fatalf("bad color = %v", err)
	}
	if err := v.SetGroupColor("工作", "#16A34A"); err != nil {
		t.Fatal(err)
	}
	if err := v.SetGroupColor("missing", "#16A34A"); !errors.Is(err, ErrGroupNotFound) {
		t.Fatalf("missing group = %v", err)
	}
	if err := v.SetGroupColor("工作", "#12345"); !errors.Is(err, ErrBadColor) {
		t.Fatalf("bad color = %v", err)
	}
	again, err := Open(path, password)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Groups()
	if len(got) != 2 || got[0].Name != "工作" || got[0].Color != "#16A34A" ||
		got[1].Name != "空分组" || got[1].Color != "#2563EB" {
		t.Fatalf("Groups = %+v", got)
	}
	if err := again.SetGroupColor("工作", ""); err != nil {
		t.Fatal(err)
	}
	if g := again.Groups(); g[0].Color != "" {
		t.Fatalf("cleared color = %q", g[0].Color)
	}
	again.Lock()
	if again.Groups() != nil {
		t.Fatal("a locked vault returned groups")
	}
}

func TestOpenLegacyEntryArray(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	key, err := deriveKey(password, salt, kdfN, kdfR, kdfP)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := json.Marshal([]Entry{{Name: "OLD", Value: "legacy", Updated: time.Now().UTC()}})
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	sealed := gcm.Seal(nil, nonce, plain, nil)
	old := file{
		Version: 1,
		KDF:     "scrypt",
		N:       kdfN, R: kdfR, P: kdfP,
		Salt:  base64.StdEncoding.EncodeToString(salt),
		Nonce: base64.StdEncoding.EncodeToString(nonce),
		Data:  base64.StdEncoding.EncodeToString(sealed),
	}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := v.Get("OLD"); !ok || got != "legacy" {
		t.Fatalf("legacy vault Get = %q, %v", got, ok)
	}
}

func TestOpenVersion2StringGroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	key, err := deriveKey(password, salt, kdfN, kdfR, kdfP)
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"entries":[{"name":"K","value":"v","group":"旧组","updated":"2026-01-01T00:00:00Z"}],"groups":["旧组","空组"]}`)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(file{
		Version: 2, KDF: "scrypt", N: kdfN, R: kdfR, P: kdfP,
		Salt:  base64.StdEncoding.EncodeToString(salt),
		Nonce: base64.StdEncoding.EncodeToString(nonce),
		Data:  base64.StdEncoding.EncodeToString(gcm.Seal(nil, nonce, plain, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, password)
	if err != nil {
		t.Fatal(err)
	}
	groups := v.Groups()
	if len(groups) != 2 || groups[0].Name != "旧组" || groups[1].Name != "空组" {
		t.Fatalf("Groups = %+v", groups)
	}
}

func TestRenameGroupUpdatesEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	v, err := Create(path, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("KEY", "value", "工作", ""); err != nil {
		t.Fatal(err)
	}
	if err := v.SetGroupColor("工作", "#7C3AED"); err != nil {
		t.Fatal(err)
	}
	if err := v.AddGroup("其他", "#16A34A"); err != nil {
		t.Fatal(err)
	}
	if err := v.RenameGroup("工作", "其他"); !errors.Is(err, ErrGroupExists) {
		t.Fatalf("rename onto existing = %v", err)
	}
	if err := v.RenameGroup("missing", "新名"); !errors.Is(err, ErrGroupNotFound) {
		t.Fatalf("rename missing = %v", err)
	}
	if err := v.RenameGroup("工作", "工作二"); err != nil {
		t.Fatal(err)
	}
	e, ok := v.Entry("KEY")
	if !ok || e.Group != "工作二" {
		t.Fatalf("entry after rename = %+v, %v", e, ok)
	}
	groups := v.Groups()
	if len(groups) != 2 || groups[0].Name != "其他" || groups[1].Name != "工作二" || groups[1].Color != "#7C3AED" {
		t.Fatalf("Groups = %+v", groups)
	}
	again, err := Open(path, password)
	if err != nil {
		t.Fatal(err)
	}
	e, ok = again.Entry("KEY")
	if !ok || e.Group != "工作二" {
		t.Fatalf("reopened entry = %+v, %v", e, ok)
	}
}

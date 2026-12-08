// Package vault stores secrets in one encrypted file. The master password
// never leaves the process: a scrypt key unlocks an AES-256-GCM payload.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/scrypt"
)

const (
	fileVersion = 1
	keyLen      = 32
	saltLen     = 16

	kdfN = 1 << 15
	kdfR = 8
	kdfP = 1

	// MinPasswordLength is what the app and the CLI enforce.
	MinPasswordLength = 8
	maxNameLength     = 128
	maxValueLength    = 1 << 20
	maxNoteLength     = 4096
)

var (
	// ErrWrongPassword means the file did not decrypt with this password.
	ErrWrongPassword = errors.New("wrong master password")
	// ErrExists means Create was called for a vault that already exists.
	ErrExists = errors.New("a vault already exists")
	// ErrLocked means the vault must be unlocked first.
	ErrLocked = errors.New("vault is locked")
	// ErrNotFound means no entry has that name.
	ErrNotFound = errors.New("secret not found")
	// ErrNameExists means another entry already uses that name.
	ErrNameExists = errors.New("secret name already exists")
	// ErrBadName means the name is empty, too long or has control characters.
	ErrBadName = errors.New("invalid secret name")
)

// Entry is one stored secret.
type Entry struct {
	Name    string    `json:"name"`
	Value   string    `json:"value"`
	Note    string    `json:"note,omitempty"`
	Updated time.Time `json:"updated"`
}

// Meta is an entry without its value, for lists.
type Meta struct {
	Name    string    `json:"name"`
	Note    string    `json:"note,omitempty"`
	Updated time.Time `json:"updated"`
}

// Vault is the unlocked state. Lock zeroes the key.
type Vault struct {
	mu      sync.RWMutex
	path    string
	key     []byte
	salt    []byte
	entries []Entry
}

type file struct {
	Version int    `json:"version"`
	KDF     string `json:"kdf"`
	N       int    `json:"n"`
	R       int    `json:"r"`
	P       int    `json:"p"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

// Exists reports whether a vault file is at path.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Create makes a new, empty vault and returns it unlocked.
func Create(path, password string) (*Vault, error) {
	if len(password) < MinPasswordLength {
		return nil, fmt.Errorf("master password must be at least %d characters", MinPasswordLength)
	}
	if Exists(path) {
		return nil, ErrExists
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := deriveKey(password, salt, kdfN, kdfR, kdfP)
	if err != nil {
		return nil, err
	}
	v := &Vault{path: path, key: key, salt: salt}
	if err := v.saveLocked(); err != nil {
		v.Lock()
		return nil, err
	}
	return v, nil
}

// Open decrypts the vault at path with password.
func Open(path, password string) (*Vault, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read vault: %w", err)
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("vault file is damaged: %w", err)
	}
	if f.Version != fileVersion {
		return nil, fmt.Errorf("vault version %d is not supported", f.Version)
	}
	if f.KDF != "scrypt" {
		return nil, fmt.Errorf("unknown key derivation %q", f.KDF)
	}
	salt, err := base64.StdEncoding.DecodeString(f.Salt)
	if err != nil || len(salt) < 8 {
		return nil, fmt.Errorf("vault file is damaged: bad salt")
	}
	nonce, err := base64.StdEncoding.DecodeString(f.Nonce)
	if err != nil {
		return nil, fmt.Errorf("vault file is damaged: %w", err)
	}
	data, err := base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		return nil, fmt.Errorf("vault file is damaged: %w", err)
	}
	if !validParams(f.N, f.R, f.P) {
		return nil, errors.New("vault file names invalid scrypt parameters")
	}
	key, err := deriveKey(password, salt, f.N, f.R, f.P)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		wipe(key)
		return nil, fmt.Errorf("vault file is damaged: bad nonce")
	}
	plain, err := gcm.Open(nil, nonce, data, nil)
	if err != nil {
		wipe(key)
		return nil, ErrWrongPassword
	}
	var entries []Entry
	if err := json.Unmarshal(plain, &entries); err != nil {
		wipe(key)
		return nil, fmt.Errorf("vault contents are damaged: %w", err)
	}
	return &Vault{path: path, key: key, salt: salt, entries: entries}, nil
}

// Lock forgets the key and every secret in memory.
func (v *Vault) Lock() {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	wipe(v.key)
	v.key = nil
	for i := range v.entries {
		v.entries[i].Value = ""
	}
	v.entries = nil
}

// Locked reports whether the vault needs a password.
func (v *Vault) Locked() bool {
	if v == nil {
		return true
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.key == nil
}

// Path is the vault file.
func (v *Vault) Path() string {
	if v == nil {
		return ""
	}
	return v.path
}

// List returns the entries without their values, sorted by name.
func (v *Vault) List() []Meta {
	if v == nil {
		return nil
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]Meta, 0, len(v.entries))
	for _, e := range v.entries {
		out = append(out, Meta{Name: e.Name, Note: e.Note, Updated: e.Updated})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns a secret's value.
func (v *Vault) Get(name string) (string, bool) {
	if v == nil {
		return "", false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.key == nil {
		return "", false
	}
	for _, e := range v.entries {
		if subtle.ConstantTimeCompare([]byte(e.Name), []byte(name)) == 1 {
			return e.Value, true
		}
	}
	return "", false
}

// Entry returns an entry with its value.
func (v *Vault) Entry(name string) (Entry, bool) {
	if v == nil {
		return Entry{}, false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.key == nil {
		return Entry{}, false
	}
	for _, e := range v.entries {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}

// Put adds or replaces a secret and saves the vault.
func (v *Vault) Put(name, value, note string) error {
	name = strings.TrimSpace(name)
	if err := ValidateName(name); err != nil {
		return err
	}
	if len(value) > maxValueLength {
		return fmt.Errorf("secret is longer than %d bytes", maxValueLength)
	}
	if len(note) > maxNoteLength {
		return fmt.Errorf("note is longer than %d characters", maxNoteLength)
	}
	if v == nil || v.Locked() {
		return ErrLocked
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	next := append([]Entry(nil), v.entries...)
	found := false
	for i := range next {
		if next[i].Name == name {
			next[i].Value = value
			next[i].Note = note
			next[i].Updated = time.Now().UTC()
			found = true
			break
		}
	}
	if !found {
		next = append(next, Entry{Name: name, Value: value, Note: note, Updated: time.Now().UTC()})
	}
	old := v.entries
	v.entries = next
	if err := v.saveLocked(); err != nil {
		v.entries = old
		return err
	}
	return nil
}

// Update replaces a secret's name, value and note in one save. Renaming
// to an existing name fails; renaming to the same name only updates the
// other fields.
func (v *Vault) Update(old, new, value, note string) error {
	old = strings.TrimSpace(old)
	new = strings.TrimSpace(new)
	if old == "" {
		return ErrNotFound
	}
	if err := ValidateName(new); err != nil {
		return err
	}
	if len(value) > maxValueLength {
		return fmt.Errorf("secret is longer than %d bytes", maxValueLength)
	}
	if len(note) > maxNoteLength {
		return fmt.Errorf("note is longer than %d characters", maxNoteLength)
	}
	if v == nil || v.Locked() {
		return ErrLocked
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	next := append([]Entry(nil), v.entries...)
	idx := -1
	for i := range next {
		if next[i].Name == old {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	if new != old {
		for i := range next {
			if i != idx && next[i].Name == new {
				return ErrNameExists
			}
		}
		next[idx].Name = new
	}
	next[idx].Value = value
	next[idx].Note = note
	next[idx].Updated = time.Now().UTC()
	previous := v.entries
	v.entries = next
	if err := v.saveLocked(); err != nil {
		v.entries = previous
		return err
	}
	return nil
}

// Delete removes a secret and saves the vault.
func (v *Vault) Delete(name string) error {
	if v == nil || v.Locked() {
		return ErrLocked
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	next := make([]Entry, 0, len(v.entries))
	found := false
	for _, e := range v.entries {
		if e.Name == name {
			found = true
			continue
		}
		next = append(next, e)
	}
	if !found {
		return ErrNotFound
	}
	old := v.entries
	v.entries = next
	if err := v.saveLocked(); err != nil {
		v.entries = old
		return err
	}
	return nil
}

// ValidateName checks a name as the CLI will spell it on a command line.
func ValidateName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return ErrBadName
	}
	for _, r := range name {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.IsSpace(r) {
			return ErrBadName
		}
	}
	return nil
}

// saveLocked encrypts and atomically replaces the vault file. The caller
// holds v.mu.
func (v *Vault) saveLocked() error {
	if v.key == nil {
		return ErrLocked
	}
	plain, err := json.Marshal(v.entries)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := gcm.Seal(nil, nonce, plain, nil)
	f := file{
		Version: fileVersion,
		KDF:     "scrypt",
		N:       kdfN,
		R:       kdfR,
		P:       kdfP,
		Salt:    base64.StdEncoding.EncodeToString(v.salt),
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Data:    base64.StdEncoding.EncodeToString(sealed),
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(v.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vault-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, v.path)
}

func deriveKey(password string, salt []byte, n, r, p int) ([]byte, error) {
	if !validParams(n, r, p) {
		return nil, errors.New("vault file names invalid scrypt parameters")
	}
	return scrypt.Key([]byte(password), salt, n, r, p, keyLen)
}

// validParams keeps a damaged or hostile file from asking for gigabytes
// of scrypt memory.
func validParams(n, r, p int) bool {
	return n >= 1<<10 && n <= 1<<20 && n&(n-1) == 0 &&
		r >= 1 && r <= 32 && p >= 1 && p <= 16
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

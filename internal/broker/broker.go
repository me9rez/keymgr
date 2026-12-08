// Package broker is the local channel between the unlocked desktop app and
// the CLI. It listens on loopback only, with a random token, and answers
// "get one secret by name" and "list names" while the vault is unlocked.
package broker

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"keymgr/internal/vault"
)

var (
	// ErrNotRunning means no unlocked app is serving the CLI.
	ErrNotRunning = errors.New("keymgr app is not running or is locked")
	// ErrAlreadyRunning means another app already serves this file.
	ErrAlreadyRunning = errors.New("keymgr app is already running")
	// ErrDenied means the token did not match.
	ErrDenied = errors.New("keymgr refused the request")
)

// Provider is the unlocked state the app lends to the CLI.
type Provider interface {
	Secret(name string) (string, bool)
	List() []vault.Meta
}

// Info is what the CLI reads: where to connect and with which token.
type Info struct {
	Addr    string    `json:"addr"`
	Token   string    `json:"token"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
}

type request struct {
	Token string `json:"token"`
	Op    string `json:"op"`
	Name  string `json:"name,omitempty"`
}

type response struct {
	OK      bool         `json:"ok"`
	Value   string       `json:"value,omitempty"`
	Entries []vault.Meta `json:"entries,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// Server serves one unlocked vault.
type Server struct {
	ln       net.Listener
	infoPath string
	info     Info
	provider Provider
	onAccess func(op, name string)

	closeOnce sync.Once
}

// Start listens on loopback and writes infoPath for the CLI. onAccess may
// be nil; it runs after a successful read or listing.
func Start(infoPath string, p Provider, onAccess func(op, name string)) (*Server, error) {
	if _, ok := Status(infoPath); ok {
		return nil, ErrAlreadyRunning
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for the CLI: %w", err)
	}
	token, err := randomToken()
	if err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{
		ln:       ln,
		infoPath: infoPath,
		info: Info{
			Addr:    ln.Addr().String(),
			Token:   token,
			PID:     os.Getpid(),
			Started: time.Now().UTC(),
		},
		provider: p,
		onAccess: onAccess,
	}
	if err := s.writeInfo(); err != nil {
		ln.Close()
		return nil, err
	}
	go s.serve()
	return s, nil
}

// Addr is the loopback address, for the app's status line.
func (s *Server) Addr() string {
	if s == nil {
		return ""
	}
	return s.info.Addr
}

// Stop closes the listener and removes the info file.
func (s *Server) Stop() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.ln.Close()
		// Remove the file only if it is still ours: another app may have
		// started after this one lost its listener.
		if cur, err := readInfo(s.infoPath); err == nil && cur.Token == s.info.Token {
			os.Remove(s.infoPath)
		}
	})
}

func (s *Server) writeInfo() error {
	if err := os.MkdirAll(filepath.Dir(s.infoPath), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.info, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(s.infoPath), ".broker-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.infoPath)
}

func (s *Server) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	var req request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}
	var resp response
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.info.Token)) != 1 {
		resp.Error = ErrDenied.Error()
	} else {
		switch req.Op {
		case "get":
			value, ok := s.provider.Secret(req.Name)
			if !ok {
				resp.Error = vault.ErrNotFound.Error()
			} else {
				resp.OK = true
				resp.Value = value
			}
		case "list":
			resp.OK = true
			resp.Entries = s.provider.List()
		case "ping":
			resp.OK = true
		default:
			resp.Error = "unknown operation"
		}
	}
	if resp.OK && (req.Op == "get" || req.Op == "list") && s.onAccess != nil {
		s.onAccess(req.Op, req.Name)
	}
	json.NewEncoder(conn).Encode(resp)
}

// Status reports a live broker at infoPath.
func Status(infoPath string) (Info, bool) {
	info, err := readInfo(infoPath)
	if err != nil {
		return Info{}, false
	}
	if err := call(info, request{Token: info.Token, Op: "ping"}, 400*time.Millisecond); err != nil {
		return info, false
	}
	return info, true
}

// Get asks the running app for one secret.
func Get(infoPath, name string) (string, error) {
	info, err := readInfo(infoPath)
	if err != nil {
		return "", ErrNotRunning
	}
	var resp response
	if err := callResponse(info, request{Token: info.Token, Op: "get", Name: name}, 5*time.Second, &resp); err != nil {
		return "", ErrNotRunning
	}
	if !resp.OK {
		if resp.Error == vault.ErrNotFound.Error() {
			return "", vault.ErrNotFound
		}
		if resp.Error == ErrDenied.Error() {
			return "", ErrDenied
		}
		return "", errors.New(resp.Error)
	}
	return resp.Value, nil
}

// List asks the running app for the entries' metadata.
func List(infoPath string) ([]vault.Meta, error) {
	info, err := readInfo(infoPath)
	if err != nil {
		return nil, ErrNotRunning
	}
	var resp response
	if err := callResponse(info, request{Token: info.Token, Op: "list"}, 5*time.Second, &resp); err != nil {
		return nil, ErrNotRunning
	}
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	return resp.Entries, nil
}

func call(info Info, req request, timeout time.Duration) error {
	var resp response
	return callResponse(info, req, timeout, &resp)
}

func callResponse(info Info, req request, timeout time.Duration, resp *response) error {
	conn, err := net.DialTimeout("tcp", info.Addr, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return err
	}
	return json.NewDecoder(bufio.NewReader(conn)).Decode(resp)
}

func readInfo(path string) (Info, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Info{}, err
	}
	var info Info
	if err := json.Unmarshal(raw, &info); err != nil {
		return Info{}, err
	}
	if info.Addr == "" || info.Token == "" {
		return Info{}, errors.New("incomplete broker file")
	}
	return info, nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

package lexmechanic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// StateDir returns servitor's state directory: dir if given, else
// $SERVITOR_STATE, else $XDG_STATE_HOME/servitor when XDG_STATE_HOME is
// absolute, else ~/.local/state/servitor (SPEC.md, Section 4).
func StateDir(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	if s := os.Getenv("SERVITOR_STATE"); filepath.IsAbs(s) {
		return s, nil
	}
	if x := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "servitor"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding servitor's state: %w", err)
	}
	return filepath.Join(home, ".local", "state", "servitor"), nil
}

// EnlistmentPath returns where the Program's enlistment lives in the given
// state directory (see StateDir).
func (p *Program) EnlistmentPath(stateDir string) (string, error) {
	dir, err := StateDir(stateDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "lexmechanics", p.Name+".json"), nil
}

// executable is the running binary; a variable so tests can point it
// elsewhere.
var executable = os.Executable

// Enlist writes the Program's enlistment into servitor's state (stateDir, or
// the default from StateDir) and returns its path. The file is written to a
// temporary name first and then renamed, so readers never see half of it.
func (p *Program) Enlist(stateDir string) (string, error) {
	lexicon, err := p.Lexicon()
	if err != nil {
		return "", err
	}
	binary, err := describeBinary()
	if err != nil {
		return "", err
	}
	e := Enlistment{Format: Format, Enlisted: time.Now().UTC().Truncate(time.Second), Binary: binary, Lexicon: lexicon}
	path, err := p.EnlistmentPath(stateDir)
	if err != nil {
		return "", err
	}
	if err := e.Check(path); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return "", err
	}
	return path, nil
}

// Delist removes the Program's enlistment. It succeeds if there is none.
func (p *Program) Delist(stateDir string) error {
	path, err := p.EnlistmentPath(stateDir)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func describeBinary() (Binary, error) {
	exe, err := executable()
	if err != nil {
		return Binary{}, fmt.Errorf("finding this binary: %w", err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return Binary{}, fmt.Errorf("resolving this binary: %w", err)
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return Binary{}, err
	}
	f, err := os.Open(exe)
	if err != nil {
		return Binary{}, err
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return Binary{}, fmt.Errorf("hashing %s: %w", exe, err)
	}
	return Binary{Path: exe, SHA256: hex.EncodeToString(h.Sum(nil)), Size: size}, nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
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
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	// Make the rename itself durable.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

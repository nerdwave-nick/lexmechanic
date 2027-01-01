package lexmechanic

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Enlistment is the file `lex enlist` writes into servitor's state
// (SPEC.md, Section 4).
type Enlistment struct {
	Format   int       `json:"lexmechanic"`
	Enlisted time.Time `json:"enlisted"`
	Binary   Binary    `json:"binary"`
	Lexicon  Lexicon   `json:"lexicon"`
}

// Binary identifies the executable that enlisted.
type Binary struct {
	Path   string `json:"path"`   // absolute, symlinks resolved
	SHA256 string `json:"sha256"` // lower-case hex
	Size   int64  `json:"size"`
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Check reports every way the enlistment breaks the contract, including its
// lexicon's problems, joined into one error, or nil. file, when not empty,
// is the enlistment's file name, which must be named after the lexicon.
func (e *Enlistment) Check(file string) error {
	var problems []error
	fail := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }

	if e.Format != Format {
		fail("enlistment format %d, want %d", e.Format, Format)
	}
	if e.Enlisted.IsZero() {
		fail("the enlistment has no time")
	}
	if !filepath.IsAbs(e.Binary.Path) {
		fail("binary path %q is not absolute", e.Binary.Path)
	}
	if !sha256Hex.MatchString(e.Binary.SHA256) {
		fail("binary sha256 %q is not 64 lower-case hex digits", e.Binary.SHA256)
	}
	if e.Binary.Size < 0 {
		fail("binary size %d is negative", e.Binary.Size)
	}
	if file != "" && e.Lexicon.Name != "" && strings.TrimSuffix(filepath.Base(file), ".json") != e.Lexicon.Name {
		fail("an enlistment of %q must be named %s.json", e.Lexicon.Name, e.Lexicon.Name)
	}
	if err := e.Lexicon.Check(); err != nil {
		problems = append(problems, fmt.Errorf("lexicon: %w", err))
	}
	return errors.Join(problems...)
}

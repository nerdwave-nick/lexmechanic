package lexmechanic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/nerdwave-nick/nwcli"
)

// Program is a lexmechanic: its machine-spirits and their handlers. From
// the declaration, Main builds the command line (SPEC.md, Section 2), help,
// shell completion, the lexicon, enlistment and, with a Daemon, a resident
// process that the commands forward to.
//
// A Program must not be changed after its first use.
type Program struct {
	Name    string // the command name, e.g. "quad-cortex"
	Title   string // a human name, e.g. "Quad Cortex"
	Version string
	Summary string // one line for the root help page

	Spirits []*Spirit

	// Completers supply the candidates of Dynamic facets and omens, by
	// name. They also answer `__complete`, so they should be quick and must
	// not block on an unreachable device.
	Completers map[string]nwcli.Completer

	// Daemon, when set, adds `lex serve` and forwards every command except
	// help and the lex namespace to the running daemon.
	Daemon *Daemon

	once    sync.Once
	tree    *nwcli.Command
	treeErr error
}

// Spirit is one machine-spirit: read with Scan, set with Enact, and any
// number of incantations. A spirit without Scan cannot be read; one without
// Enact can only be read.
type Spirit struct {
	Name        string
	Summary     string
	Description string

	// Facets select one instance of the machine-spirit, such as a row.
	// Scan and Enact receive them in this order.
	Facets []Facet
	// Omen describes what the spirit shows and can be enacted into. For a
	// spirit without Enact it is published as the lexicon's omens, unless
	// it is the zero Value.
	Omen nwcli.Value
	// OmenName names the omen in help, e.g. "SCENE" (default "OMEN").
	OmenName string

	// Scan returns the current omen for the given facets.
	Scan func(ctx context.Context, facets []string) (string, error)
	// Enact brings the spirit into omen for the given facets and returns once
	// the change is confirmed. Return an error wrapping ErrUnconfirmed when
	// the outcome is unknown, and NeedsConsent, before changing anything, when
	// the caller should agree to a consequence first.
	Enact func(ctx context.Context, facets []string, omen string) error
	// Foresees says that Enact changes nothing while Foreseeing. Only then
	// does enact offer --foresee.
	Foresees bool
	// Sways names the machine-spirits whose omens may change when this one is
	// enacted or one of its incantations is spoken, such as the mutes a
	// preset brings along. Callers set this one first and those after it.
	// Machine-spirits must not sway each other in a circle.
	Sways []string

	Incantations []*Incantation
}

// Facet is one operand selecting an instance of a machine-spirit.
type Facet struct {
	Name  string // e.g. "ROW"
	Value nwcli.Value
}

// Incantation is a command of a machine-spirit that does something without
// being read or set. Operands' values are checked before Run, but not their
// number beyond Max: Run must check that the operands it needs were given,
// and return an error wrapping ErrUsage if not. Like Enact, Run may return
// NeedsConsent, and Foresees says that it changes nothing while Foreseeing.
type Incantation struct {
	Name        string
	Summary     string
	Description string
	Operands    nwcli.Operands
	Run         func(ctx context.Context, operands []string) error
	Foresees    bool
}

// ErrUnconfirmed marks an outcome the lexmechanic cannot confirm: the change
// may or may not have happened. Commands failing with it exit with status 3.
var ErrUnconfirmed = errors.New("outcome unconfirmed")

// ErrUsage marks an argument a handler rejects, such as an unknown alias.
// Commands failing with it exit with status 2.
var ErrUsage = errors.New("usage")

// Choice is a value that must be one of choices. Choice, Dynamic, Number and
// Free build the values of facets and omens.
func Choice(choices ...string) nwcli.Value {
	return nwcli.Value{Kind: nwcli.Choice, Choices: choices}
}

// Dynamic is a value whose candidates come from the named completer.
func Dynamic(completer string) nwcli.Value {
	return nwcli.Value{Kind: nwcli.Dynamic, Completer: completer}
}

// Number is a numeric value, optionally bounded (nil for any number).
func Number(r *nwcli.Range) nwcli.Value { return nwcli.Value{Kind: nwcli.Number, Range: r} }

// Free is a value of any text.
func Free() nwcli.Value { return nwcli.Value{Kind: nwcli.Free} }

// Command returns the Program's command tree, building it on first use. It
// fails when the declaration breaks the contract or nwcli's rules; a
// lexmechanic must then refuse to start.
func (p *Program) Command() (*nwcli.Command, error) {
	p.once.Do(func() { p.tree, p.treeErr = p.build() })
	return p.tree, p.treeErr
}

func (p *Program) build() (*nwcli.Command, error) {
	if err := p.checkDeclaration(); err != nil {
		return nil, err
	}
	root := &nwcli.Command{Name: p.Name, Summary: p.Summary}
	for _, s := range p.Spirits {
		root.Commands = append(root.Commands, s.command())
	}
	root.Commands = append(root.Commands, p.lexCommand())
	if err := errors.Join(p.sways().checkSways()...); err != nil {
		return nil, fmt.Errorf("lexmechanic %s: %w", p.Name, err)
	}
	if err := root.Validate(); err != nil {
		return nil, fmt.Errorf("lexmechanic %s: %w", p.Name, err)
	}
	return root, nil
}

// sways is the part of the lexicon that tells which machine-spirits sway
// which.
func (p *Program) sways() *Lexicon {
	l := &Lexicon{}
	for _, s := range p.Spirits {
		l.MachineSpirits = append(l.MachineSpirits, MachineSpirit{Path: []string{s.Name}, Sways: s.Sways})
	}
	return l
}

func (p *Program) checkDeclaration() error {
	var problems []error
	fail := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	if p.Name == "" || strings.HasPrefix(p.Name, "-") {
		fail("a lexmechanic needs a name")
	}
	for _, s := range p.Spirits {
		switch {
		case s.Name == "":
			fail("a machine-spirit needs a name")
			continue
		case s.Name == Namespace:
			fail("machine-spirit %q: %q is reserved", s.Name, Namespace)
		case strings.HasPrefix(s.Name, "__"):
			fail("machine-spirit %q: names beginning with __ are reserved", s.Name)
		}
		if s.Scan == nil && s.Enact == nil && len(s.Incantations) == 0 {
			fail("machine-spirit %q has no Scan, Enact or incantations", s.Name)
		}
		if s.Foresees && s.Enact == nil {
			fail("machine-spirit %q foresees without an Enact", s.Name)
		}
		for _, f := range s.Facets {
			if f.Name == "" {
				fail("machine-spirit %q: a facet needs a name", s.Name)
			}
		}
		values := []nwcli.Value{s.Omen}
		for _, f := range s.Facets {
			values = append(values, f.Value)
		}
		for _, i := range s.Incantations {
			values = append(values, i.Operands.Value)
			for _, pos := range i.Operands.Positions {
				values = append(values, pos.Value)
			}
		}
		for _, v := range values {
			if v.Kind == nwcli.Dynamic && p.Completers[v.Completer] == nil {
				fail("machine-spirit %q: no completer named %q", s.Name, v.Completer)
			}
		}
		for _, i := range s.Incantations {
			switch {
			case i.Name == VerbScan || i.Name == VerbEnact:
				fail("machine-spirit %q: incantation %q uses a reserved verb", s.Name, i.Name)
			case strings.HasPrefix(i.Name, "__"):
				fail("machine-spirit %q: incantation %q: names beginning with __ are reserved", s.Name, i.Name)
			case i.Run == nil:
				fail("machine-spirit %q: incantation %q has no Run", s.Name, i.Name)
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("lexmechanic %s: %w", p.Name, errors.Join(problems...))
	}
	return nil
}

func (s *Spirit) omenName() string {
	if s.OmenName != "" {
		return s.OmenName
	}
	return "OMEN"
}

func operands(ps []nwcli.Position) nwcli.Operands {
	if len(ps) == 0 {
		return nwcli.Operands{}
	}
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.Name
	}
	return nwcli.Operands{Usage: strings.Join(names, " "), Max: len(ps), Positions: ps}
}

func (s *Spirit) facetPositions() []nwcli.Position {
	ps := make([]nwcli.Position, len(s.Facets))
	for i, f := range s.Facets {
		ps[i] = nwcli.Position{Name: f.Name, Value: f.Value}
	}
	return ps
}

func (s *Spirit) command() *nwcli.Command {
	c := &nwcli.Command{Name: s.Name, Summary: s.Summary, Description: s.Description}
	if s.Scan != nil {
		c.Commands = append(c.Commands, &nwcli.Command{
			Name:     VerbScan,
			Summary:  "Print the omen " + s.Name + " shows",
			Operands: operands(s.facetPositions()),
		})
	}
	if s.Enact != nil {
		all := append(s.facetPositions(), nwcli.Position{Name: s.omenName(), Value: s.Omen})
		c.Commands = append(c.Commands, &nwcli.Command{
			Name:     VerbEnact,
			Summary:  "Bring " + s.Name + " into an omen; returns once confirmed",
			Operands: operands(all),
			Flags:    changeFlags(s.Foresees),
		})
	}
	for _, i := range s.Incantations {
		c.Commands = append(c.Commands, &nwcli.Command{Name: i.Name, Summary: i.Summary, Description: i.Description, Operands: i.Operands, Flags: changeFlags(i.Foresees)})
	}
	return c
}

func (p *Program) lexCommand() *nwcli.Command {
	state := nwcli.Flag{Name: "state", Usage: "servitor's state `DIR` (default: $SERVITOR_STATE, $XDG_STATE_HOME/servitor or ~/.local/state/servitor)", Value: nwcli.Value{Kind: nwcli.Dir}}
	lex := &nwcli.Command{Name: Namespace, Summary: "The lexmechanic contract", Commands: []*nwcli.Command{
		{Name: "expound", Summary: "Print the lexicon as JSON"},
		{Name: "enlist", Summary: "Enlist with servitor: write the lexicon and this binary's hash to its state", Flags: []nwcli.Flag{state}},
		{Name: "delist", Summary: "Withdraw the enlistment", Flags: []nwcli.Flag{state}},
		{Name: "completion", Summary: "Print the shell completion script", Operands: nwcli.Operands{
			Usage: "SHELL", Max: 1, Value: nwcli.Value{Kind: nwcli.Choice, Choices: []string{"bash", "zsh", "fish"}},
		}},
	}}
	if p.Daemon != nil {
		lex.Commands = append(lex.Commands, &nwcli.Command{Name: "serve", Summary: "Run the daemon the commands forward to"})
	}
	return lex
}

// Lexicon returns the Program's lexicon, as `lex expound` prints it.
func (p *Program) Lexicon() (Lexicon, error) {
	root, err := p.Command()
	if err != nil {
		return Lexicon{}, err
	}
	l := Lexicon{Format: Format, Name: p.Name, Title: p.Title, Version: p.Version, CLI: root.Describe()}
	for _, s := range p.Spirits {
		m := MachineSpirit{Path: []string{s.Name}, Sways: s.Sways}
		if s.Scan != nil {
			m.Scan = []string{s.Name, VerbScan}
		}
		if s.Enact != nil {
			m.Enact = []string{s.Name, VerbEnact}
		} else if s.Scan != nil && !isZeroValue(s.Omen) {
			m.Omens = describeValue(s.Omen)
		}
		for _, i := range s.Incantations {
			m.Incantations = append(m.Incantations, []string{s.Name, i.Name})
		}
		l.MachineSpirits = append(l.MachineSpirits, m)
	}
	if err := l.Check(); err != nil {
		return Lexicon{}, fmt.Errorf("lexmechanic %s: %w", p.Name, err)
	}
	return l, nil
}

func isZeroValue(v nwcli.Value) bool {
	return v.Kind == nwcli.Free && len(v.Choices) == 0 && v.Completer == "" && v.Range == nil
}

// describeValue describes a value the way nwcli's Describe does, by
// describing a one-operand command.
func describeValue(v nwcli.Value) *nwcli.ValueDescription {
	c := &nwcli.Command{Name: "x", Operands: nwcli.Operands{Usage: "X", Max: 1, Value: v}}
	d := c.Describe().Command.Operands.Value
	return d
}

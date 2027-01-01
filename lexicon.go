// Package lexmechanic holds the lexmechanic contract in Go: the lexicon a
// lexmechanic expounds, the enlistment it writes into servitor's state, and
// the rules both must follow (SPEC.md).
package lexmechanic

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nerdwave-nick/nwcli"
)

// Format is the version of the lexicon and enlistment layouts.
const Format = 1

// Reserved names (SPEC.md, Section 2).
const (
	// Namespace is the top-level command holding the contract's own
	// commands; it is never a machine-spirit.
	Namespace = "lex"
	// VerbScan and VerbEnact read and set a machine-spirit; they are never
	// incantations.
	VerbScan  = "scan"
	VerbEnact = "enact"
	// CompleteCommand is the hidden completion command (nwcli's protocol),
	// the only command allowed to begin with "__".
	CompleteCommand = "__complete"
)

// Lexicon is what a lexmechanic prints for `lex expound`.
type Lexicon struct {
	Format  int    `json:"lexmechanic"`
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
	// CLI is the lexmechanic's command tree, the single source of names,
	// help texts, facets and omens.
	CLI            nwcli.Description `json:"cli"`
	MachineSpirits []MachineSpirit   `json:"machine-spirits"`
}

// MachineSpirit names the commands of one machine-spirit in the command
// tree. Paths are the words typed after the lexmechanic's name.
type MachineSpirit struct {
	Path  []string `json:"path"`
	Scan  []string `json:"scan,omitempty"`
	Enact []string `json:"enact,omitempty"`
	// Omens declares what a machine-spirit that can't be enacted shows. An
	// enactable one takes its omens from enact's last operand position.
	Omens        *nwcli.ValueDescription `json:"omens,omitempty"`
	Incantations [][]string              `json:"incantations,omitempty"`
	// Sways names the machine-spirits whose omens may change when this one is
	// enacted or one of its incantations is spoken. Never in a circle.
	Sways []string `json:"sways,omitempty"`
}

// Check reports every way the lexicon breaks the contract, joined into one
// error, or nil.
func (l *Lexicon) Check() error {
	var problems []error
	fail := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }

	if l.Format != Format {
		fail("lexicon format %d, want %d", l.Format, Format)
	}
	if l.CLI.Format != nwcli.DescriptionFormat {
		fail("cli: nwcli format %d, want %d", l.CLI.Format, nwcli.DescriptionFormat)
	}
	root := l.CLI.Command
	if l.Name == "" {
		fail("the lexicon has no name")
	} else if root.Name != l.Name {
		fail("cli root %q is not the lexmechanic %q", root.Name, l.Name)
	}
	for _, c := range root.Commands {
		if strings.HasPrefix(c.Name, "__") && c.Name != CompleteCommand {
			fail("command %q uses the reserved prefix __", c.Name)
		}
	}
	for _, s := range l.MachineSpirits {
		problems = append(problems, s.check(root)...)
	}
	problems = append(problems, l.checkSways()...)
	return errors.Join(problems...)
}

// checkSways checks that machine-spirits sway known others, each named once,
// and that none sways itself, directly or through others: then there is
// always an order in which each is set after everything that sways it.
func (l *Lexicon) checkSways() []error {
	var problems []error
	known := map[string]bool{}
	for _, s := range l.MachineSpirits {
		if len(s.Path) == 1 {
			known[s.Path[0]] = true
		}
	}
	for _, s := range l.MachineSpirits {
		if len(s.Path) != 1 {
			continue
		}
		name, seen := s.Path[0], map[string]bool{}
		for _, other := range s.Sways {
			switch {
			case !known[other]:
				problems = append(problems, fmt.Errorf("machine-spirit %q sways %q, which is no machine-spirit", name, other))
			case seen[other]:
				problems = append(problems, fmt.Errorf("machine-spirit %q sways %q twice", name, other))
			}
			seen[other] = true
		}
		if slices.Contains(l.Swayed(name), name) {
			problems = append(problems, fmt.Errorf("machine-spirit %q sways itself, directly or through others", name))
		}
	}
	return problems
}

// Swayed names every machine-spirit the one named sways, directly or
// through others, in the order of the lexicon.
func (l *Lexicon) Swayed(name string) []string {
	reached := map[string]bool{}
	var reach func(string)
	reach = func(from string) {
		for _, s := range l.MachineSpirits {
			if len(s.Path) != 1 || s.Path[0] != from {
				continue
			}
			for _, other := range s.Sways {
				if !reached[other] {
					reached[other] = true
					reach(other)
				}
			}
		}
	}
	reach(name)
	var out []string
	for _, s := range l.MachineSpirits {
		if len(s.Path) == 1 && reached[s.Path[0]] {
			out = append(out, s.Path[0])
		}
	}
	return out
}

func (s MachineSpirit) check(root nwcli.CommandDescription) []error {
	var problems []error
	where := strings.Join(s.Path, " ")
	fail := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf("machine-spirit %q: "+format, append([]any{where}, args...)...))
	}

	switch {
	case len(s.Path) != 1:
		fail("its path must be one top-level command")
		return problems
	case s.Path[0] == Namespace:
		fail("%q is reserved", Namespace)
		return problems
	case find(root, s.Path) == nil:
		fail("not a command")
		return problems
	}

	for _, incantation := range s.Incantations {
		said := strings.Join(incantation, " ")
		switch {
		case len(incantation) < 2 || !slices.Equal(incantation[:len(s.Path)], s.Path):
			fail("incantation %q is outside the machine-spirit", said)
		case incantation[len(incantation)-1] == VerbScan || incantation[len(incantation)-1] == VerbEnact:
			fail("incantation %q uses a reserved verb", said)
		case find(root, incantation) == nil:
			fail("incantation %q is not a command", said)
		default:
			checkFlags(said, find(root, incantation), fail)
		}
	}

	var facets []nwcli.PositionDescription
	facetsKnown := false
	if s.Scan != nil {
		scan := find(root, s.Scan)
		switch {
		case scan == nil:
			fail("scan %q is not a command", strings.Join(s.Scan, " "))
		default:
			typed, ok := positions(scan)
			if !ok {
				fail("scan must type every operand as a facet position")
			}
			facets, facetsKnown = typed, ok
			for _, f := range scan.Flags {
				if f.Name == FlagConsent || f.Name == FlagForesee {
					fail("scan changes nothing and can't take --%s", f.Name)
				}
			}
		}
	}
	if s.Enact != nil {
		if s.Omens != nil {
			fail("omens come from enact's last position; drop omens")
		}
		enact := find(root, s.Enact)
		if enact == nil {
			fail("enact %q is not a command", strings.Join(s.Enact, " "))
			return problems
		}
		checkFlags(strings.Join(s.Enact, " "), enact, fail)
		typed, ok := positions(enact)
		switch {
		case !ok || len(typed) == 0:
			fail("enact must type its facets and omen as positions")
		case facetsKnown && !slices.Equal(names(typed[:len(typed)-1]), names(facets)):
			fail("enact must take scan's facets %v, then the omen", names(facets))
		case facetsKnown && !sameValues(typed[:len(typed)-1], facets):
			fail("enact's facets must have the same kinds as scan's")
		}
	}
	return problems
}

// checkFlags checks the contract's flags on a command that changes something:
// both are switches, and a command that foresees can also be given consent.
func checkFlags(said string, c *nwcli.CommandDescription, fail func(string, ...any)) {
	has := map[string]bool{}
	for _, f := range c.Flags {
		if f.Name != FlagConsent && f.Name != FlagForesee {
			continue
		}
		has[f.Name] = true
		if !f.Switch {
			fail("%q: --%s must be a switch", said, f.Name)
		}
	}
	if has[FlagForesee] && !has[FlagConsent] {
		fail("%q has --%s but no --%s", said, FlagForesee, FlagConsent)
	}
}

// Facets returns the facet positions of a machine-spirit (scan's operand
// positions), or nil if it has none or can't be scanned.
func (l *Lexicon) Facets(s MachineSpirit) []nwcli.PositionDescription {
	if scan := find(l.CLI.Command, s.Scan); s.Scan != nil && scan != nil {
		typed, _ := positions(scan)
		return typed
	}
	return nil
}

func find(c nwcli.CommandDescription, path []string) *nwcli.CommandDescription {
	for _, name := range path {
		i := slices.IndexFunc(c.Commands, func(child nwcli.CommandDescription) bool { return child.Name == name })
		if i < 0 {
			return nil
		}
		c = c.Commands[i]
	}
	return &c
}

// positions returns a command's typed operand positions; ok is false when it
// takes operands that have no position of their own.
func positions(c *nwcli.CommandDescription) (typed []nwcli.PositionDescription, ok bool) {
	if c.Operands == nil {
		return nil, true
	}
	if c.Operands.Max != len(c.Operands.Positions) {
		return nil, false
	}
	return c.Operands.Positions, true
}

func names(ps []nwcli.PositionDescription) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}

func sameValues(a, b []nwcli.PositionDescription) bool {
	return slices.EqualFunc(a, b, func(x, y nwcli.PositionDescription) bool {
		return x.Value.Kind == y.Value.Kind && x.Value.Completer == y.Value.Completer &&
			slices.Equal(x.Value.Choices, y.Value.Choices) && sameRange(x.Value.Range, y.Value.Range)
	})
}

func sameRange(a, b *nwcli.RangeDescription) bool {
	if a == nil || b == nil {
		return a == b
	}
	eq := func(x, y *float64) bool { return x == nil && y == nil || x != nil && y != nil && *x == *y }
	return eq(a.Min, b.Min) && eq(a.Max, b.Max) && eq(a.Step, b.Step)
}

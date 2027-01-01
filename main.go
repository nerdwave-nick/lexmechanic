package lexmechanic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/nerdwave-nick/nwcli"
)

// Exit statuses (SPEC.md, Section 6.1).
const (
	ExitOK           = 0
	ExitFailed       = 1
	ExitUsage        = 2
	ExitUnconfirmed  = 3
	ExitNeedsConsent = 4
)

// Main runs the lexmechanic with the given arguments (without the program
// name) and returns its exit status. With a Daemon, commands other than help
// and the lex namespace go to the running daemon.
func (p *Program) Main(ctx context.Context, args []string) int {
	return p.Run(ctx, args, os.Stdout, os.Stderr)
}

// Run is Main with its own output streams, e.g. for tests.
func (p *Program) Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return p.run(ctx, args, stdout, stderr, true)
}

// run executes one invocation. forward is false inside the daemon. A panic in
// a handler or completer fails this command alone, so a daemon keeps serving.
func (p *Program) run(ctx context.Context, args []string, stdout, stderr io.Writer, forward bool) (code int) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		// In the daemon, this is its log and not the command's stderr.
		fmt.Fprintf(os.Stderr, "%s: panic in %q: %v\n%s", p.Name, args, r, debug.Stack())
		fmt.Fprintf(stderr, "%s: internal error: %v\n", p.Name, r)
		code = ExitFailed
		if root, err := p.Command(); err == nil {
			if parsed, err := root.Parse(args); err == nil && mayChange(parsed) {
				code = ExitUnconfirmed // a change may have happened before the panic
			}
		}
	}()
	root, err := p.Command()
	if err != nil {
		fmt.Fprintf(stderr, "%s: refusing to start: %v\n", p.Name, err)
		return ExitFailed
	}

	if len(args) > 0 && args[0] == CompleteCommand {
		if forward && p.Daemon != nil {
			if code, res := p.Daemon.forward(ctx, p.Name, args, stdout, stderr, false, true); res != absent {
				return code
			}
		}
		cands, directive := root.Complete(args[1:], p.Completers)
		nwcli.WriteCompletion(stdout, cands, directive, true)
		return ExitOK
	}

	parsed, err := root.Parse(args)
	if pe := (*nwcli.ParseError)(nil); errors.As(err, &pe) && pe.Kind == nwcli.MissingCommand {
		// A bare machine-spirit or the bare lex namespace: show its help.
		root.WriteHelp(stdout, root.Route(args).Path...)
		return ExitOK
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\nRun '%s --help' for usage.\n", p.Name, err, p.Name)
		return ExitUsage
	}
	node := root.Find(parsed.Path...)
	if parsed.Help || node == nil || len(node.Commands) > 0 {
		root.WriteHelp(stdout, parsed.Path...)
		return ExitOK
	}
	if parsed.Path[0] == Namespace {
		return p.runLex(ctx, parsed, stdout, stderr)
	}
	if forward && p.Daemon != nil {
		code, res := p.Daemon.forward(ctx, p.Name, args, stdout, stderr, mayChange(parsed), false)
		switch {
		case res != absent:
			return code
		case !p.Daemon.Direct:
			fmt.Fprintf(stderr, "%s: no daemon is running at %s; start it with '%s %s serve'\n", p.Name, p.Daemon.socket(p.Name), p.Name, Namespace)
			return ExitFailed
		}
	}
	return p.runSpirit(ctx, parsed, stdout, stderr)
}

func (p *Program) spirit(name string) *Spirit {
	for _, s := range p.Spirits {
		if s.Name == name {
			return s
		}
	}
	return nil
}

func (p *Program) runSpirit(ctx context.Context, parsed *nwcli.Parsed, stdout, stderr io.Writer) int {
	s := p.spirit(parsed.Path[0])
	verb, ops := parsed.Path[1], parsed.Operands
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s: %s %s: %v\n", p.Name, s.Name, verb, err)
		switch {
		case errors.Is(err, ErrUnconfirmed):
			return ExitUnconfirmed
		case errors.Is(err, ErrUsage):
			return ExitUsage
		}
		return ExitFailed
	}
	// settle ends an enact or an incantation.
	settle := func(err error) int {
		if question, ok := asks(err); ok {
			if given(parsed, FlagConsent) {
				return fail(fmt.Errorf("asks for consent although it was given: %s", question))
			}
			if question == "" {
				question = fmt.Sprintf("%s %s needs consent.", s.Name, verb)
			}
			fmt.Fprintln(stdout, question)
			if given(parsed, FlagForesee) {
				fmt.Fprintf(stderr, "%s: %s %s: only foreseen, nothing was changed; the command itself would ask this and need --%s\n", p.Name, s.Name, verb, FlagConsent)
				return ExitNeedsConsent
			}
			fmt.Fprintf(stderr, "%s: %s %s: nothing was changed; speak it again with --%s to go ahead\n", p.Name, s.Name, verb, FlagConsent)
			return ExitNeedsConsent
		}
		f, foresaw := only[foreseen](err)
		switch {
		case given(parsed, FlagForesee) && (err == nil || foresaw):
			if f != "" {
				fmt.Fprintln(stdout, string(f))
			}
			fmt.Fprintf(stderr, "%s: %s %s: only foreseen, nothing was changed\n", p.Name, s.Name, verb)
			return ExitOK
		case err == nil:
			return ExitOK
		}
		return fail(err)
	}
	ctx = withFlags(ctx, parsed)
	usage := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "%s: %s %s: %s\n", p.Name, s.Name, verb, fmt.Sprintf(format, a...))
		return ExitUsage
	}

	switch verb {
	case VerbScan:
		if len(ops) != len(s.Facets) {
			return usage("want %d facet(s), got %d", len(s.Facets), len(ops))
		}
		if err := checkFacets(s, ops); err != nil {
			return usage("%v", err)
		}
		omen, err := s.Scan(ctx, ops)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, omen)
		return ExitOK
	case VerbEnact:
		if len(ops) != len(s.Facets)+1 {
			return usage("want %d facet(s) and an omen, got %d operand(s)", len(s.Facets), len(ops))
		}
		if err := checkFacets(s, ops[:len(s.Facets)]); err != nil {
			return usage("%v", err)
		}
		omen := ops[len(ops)-1]
		if err := checkValue(s.omenName(), s.Omen, omen); err != nil {
			return usage("%v", err)
		}
		return settle(s.Enact(ctx, ops[:len(s.Facets)], omen))
	}
	i := slices.IndexFunc(s.Incantations, func(i *Incantation) bool { return i.Name == verb })
	incantation := s.Incantations[i]
	for n, op := range ops {
		v := incantation.Operands.ValueAt(n)
		name := "operand"
		if n < len(incantation.Operands.Positions) {
			name = incantation.Operands.Positions[n].Name
		}
		if err := checkValue(name, v, op); err != nil {
			return usage("%v", err)
		}
	}
	return settle(incantation.Run(ctx, ops))
}

func checkFacets(s *Spirit, values []string) error {
	for i, f := range s.Facets {
		if err := checkValue(f.Name, f.Value, values[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkValue rejects a choice that isn't offered and a number that isn't a
// number or falls outside its range. Free and dynamic values are the
// handler's to check.
func checkValue(name string, v nwcli.Value, given string) error {
	switch v.Kind {
	case nwcli.Choice:
		if !slices.Contains(v.Choices, given) {
			return fmt.Errorf("%s %q is not one of %s", name, given, strings.Join(v.Choices, ", "))
		}
	case nwcli.Number:
		x, err := strconv.ParseFloat(given, 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("%s %q is not a number", name, given)
		}
		if r := v.Range; r != nil {
			if r.Min != nil && x < *r.Min || r.Max != nil && x > *r.Max {
				return fmt.Errorf("%s %v is out of range %s", name, x, rangeText(r))
			}
			if r.Step != nil && !onGrid(x, *r) {
				return fmt.Errorf("%s %v is not a step of %v from %v", name, x, *r.Step, origin(*r))
			}
		}
	}
	return nil
}

func origin(r nwcli.Range) float64 {
	switch {
	case r.Min != nil:
		return *r.Min
	case r.Max != nil:
		return *r.Max
	}
	return 0
}

func onGrid(x float64, r nwcli.Range) bool {
	n := (x - origin(r)) / *r.Step
	return math.Abs(n-math.Round(n)) < 1e-9*math.Max(1, math.Abs(n))
}

func rangeText(r *nwcli.Range) string {
	lo, hi := "…", "…"
	if r.Min != nil {
		lo = strconv.FormatFloat(*r.Min, 'g', -1, 64)
	}
	if r.Max != nil {
		hi = strconv.FormatFloat(*r.Max, 'g', -1, 64)
	}
	return lo + ".." + hi
}

func (p *Program) runLex(ctx context.Context, parsed *nwcli.Parsed, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s: %s %s: %v\n", p.Name, Namespace, parsed.Path[1], err)
		return ExitFailed
	}
	stateDir := ""
	if v := parsed.Flags["state"]; len(v) > 0 {
		stateDir = v[0]
	}
	switch parsed.Path[1] {
	case "expound":
		l, err := p.Lexicon()
		if err != nil {
			return fail(err)
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(l); err != nil {
			return fail(err)
		}
	case "enlist":
		path, err := p.Enlist(stateDir)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, path)
	case "delist":
		if err := p.Delist(stateDir); err != nil {
			return fail(err)
		}
	case "completion":
		if len(parsed.Operands) != 1 {
			fmt.Fprintf(stderr, "%s: %s completion: name a shell: bash, zsh or fish\n", p.Name, Namespace)
			return ExitUsage
		}
		if err := nwcli.WriteScript(stdout, parsed.Operands[0], p.Name, CompleteCommand); err != nil {
			return fail(err)
		}
	case "serve":
		if err := p.Serve(ctx); err != nil && !errors.Is(err, context.Canceled) {
			return fail(err)
		}
	}
	return ExitOK
}

package lexmechanic

import (
	"context"
	"errors"
	"strings"

	"github.com/nerdwave-nick/nwcli"
)

// Flags of the contract (SPEC.md, Section 6.5).
const (
	FlagConsent = "consent"
	FlagForesee = "foresee"
)

type (
	consentedKey  struct{}
	foreseeingKey struct{}

	needsConsent string
	foreseen     string
)

func (q needsConsent) Error() string { return "needs consent: " + string(q) }
func (f foreseen) Error() string     { return "foreseen: " + string(f) }

// NeedsConsent is what an Enact or Incantation handler returns, before it has
// changed anything, when going ahead has a consequence its caller should
// agree to first. The question is one line for a human, such as
// `Recalling discards the unsaved changes to "Lead".` The command prints it
// and exits with status 4; the caller may speak the command again with
// --consent, for which Consented reports true.
func NeedsConsent(question string) error { return needsConsent(oneLine(question)) }

// Consented reports whether the command was given --consent. A handler then
// goes ahead without asking.
func Consented(ctx context.Context) bool { return ctx.Value(consentedKey{}) != nil }

// Foreseeing reports whether the command was given --foresee. The handler
// must then change nothing: it returns NeedsConsent where it would ask, an
// error where it would fail, and otherwise Foreseen or nil. Only handlers
// declared with Foresees are ever called this way.
func Foreseeing(ctx context.Context) bool { return ctx.Value(foreseeingKey{}) != nil }

// Foreseen is what a handler returns while Foreseeing, to say in one line
// what the command would do, worded as such: `Would recall preset 4.` The
// command prints it and exits with status 0.
func Foreseen(what string) error { return foreseen(oneLine(what)) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// changeFlags are the flags of a command that changes something.
func changeFlags(foresees bool) []nwcli.Flag {
	flags := []nwcli.Flag{{Name: FlagConsent, Switch: true, Usage: "Go ahead even where the command would ask for consent"}}
	if foresees {
		flags = append(flags, nwcli.Flag{Name: FlagForesee, Switch: true, Usage: "Only say what would happen and whether it needs consent; change nothing"})
	}
	return flags
}

func given(parsed *nwcli.Parsed, flag string) bool { return len(parsed.Flags[flag]) > 0 }

// mayChange reports whether the parsed command can change something.
func mayChange(parsed *nwcli.Parsed) bool {
	return len(parsed.Path) > 1 && parsed.Path[0] != Namespace && parsed.Path[1] != VerbScan && !given(parsed, FlagForesee)
}

// withFlags carries --consent and --foresee to the handler.
func withFlags(ctx context.Context, parsed *nwcli.Parsed) context.Context {
	if given(parsed, FlagConsent) {
		ctx = context.WithValue(ctx, consentedKey{}, true)
	}
	if given(parsed, FlagForesee) {
		ctx = context.WithValue(ctx, foreseeingKey{}, true)
	}
	return ctx
}

// asks returns the question of a NeedsConsent error.
func asks(err error) (string, bool) {
	q, ok := only[needsConsent](err)
	return string(q), ok
}

// only returns err as a T if it is one, possibly wrapped in context. An error
// that also carries other errors is not: a question or a foresight promises
// that nothing changed and nothing failed, so it must not hide those.
func only[T error](err error) (T, bool) {
	for err != nil {
		if t, ok := err.(T); ok {
			return t, true
		}
		err = errors.Unwrap(err) // nil for an error joining several
	}
	var none T
	return none, false
}

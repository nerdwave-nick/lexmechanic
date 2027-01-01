# lexmechanic

> *The law of the machine, written once and recited to every cogitator.*

A **lexmechanic** is a small program that holds dominion over one thing (a
device, a service, a mode of the machine) and can recite its **lexicon**:
its **machine-spirits**, the **omens** they show and the **incantations** it
knows. **Cogitators** (servitor and its cogitator, logis, shell completion)
read lexicons to offer help, completion and automation, and speak the
lexmechanic's commands. The words are servitor's wherever servitor has them.

Every lexmechanic speaks the same command shape:

```sh
quad-cortex scene scan               # → H
quad-cortex scene enact G            # returns once the change is confirmed
quad-cortex mute enact 2B on         # a facet: the row
quad-cortex param enact 2A/4 threshold -63  # two facets: cell and parameter
quad-cortex preset next              # an incantation
quad-cortex lex expound              # the lexicon, as JSON
quad-cortex lex enlist               # tell servitor it exists
```

- **The lexicon** embeds the lexmechanic's command tree as an
  [nwcli](https://github.com/nerdwave-nick/nwcli) description, plus which
  commands are machine-spirits, scans, enactments and incantations. Help
  texts, facets, omens, number ranges and completion all come from that one
  grammar, so they can't disagree.
- **`lex enlist`** writes `lexmechanics/<name>.json` into servitor's state,
  with the executable's path, hash and size. Cogitators find lexmechanics by
  listing one directory and can tell when an enlistment is stale.
- **servitor** can treat a machine-spirit as a rite's subject (`scan` is the
  auspex, `enact` the enact words) and an incantation as an incantation.

## Writing a lexmechanic in Go

Declare a `Program`: its machine-spirits with their facets, omen and
handlers. `Main` builds the rest from that declaration:
- the command line;
- help and shell completion;
- `lex expound`, `lex enlist`, `lex delist` and `lex completion`;
- with a `Daemon`, `lex serve` and the forwarding of commands to it.

```go
p := &lexmechanic.Program{
	Name: "rig", Title: "My rig", Version: "0.1.0",
	Spirits: []*lexmechanic.Spirit{{
		Name: "scene", Summary: "The active scene",
		Omen: lexmechanic.Choice("A", "B", "C"), OmenName: "SCENE",
		Scan:  func(ctx context.Context, _ []string) (string, error) { return rig.Scene(), nil },
		Enact: func(ctx context.Context, _ []string, omen string) error { return rig.SetScene(ctx, omen) },
	}},
	Daemon: &lexmechanic.Daemon{Run: rig.KeepConnected},
}
os.Exit(p.Main(ctx, os.Args[1:]))
```

The SDK checks every argument before a handler runs: choices, numbers
against their range and step, and the number of facets. A handler returns
an error wrapping `ErrUnconfirmed` when it can't tell whether a change
happened (exit status 3).

A handler whose change has a consequence the user should agree to returns
`NeedsConsent` with a question, before changing anything. The command prints
the question and exits with status 4, and its caller repeats it with
`--consent`. Setting `Foresees` also offers `--foresee`, which only says what
would happen:

```go
Foresees: true,
Enact: func(ctx context.Context, _ []string, omen string) error {
	if rig.Dirty() && !lexmechanic.Consented(ctx) {
		return lexmechanic.NeedsConsent("Recalling discards your unsaved changes.")
	}
	if lexmechanic.Foreseeing(ctx) {
		return lexmechanic.Foreseen("Would recall preset " + omen + ".")
	}
	return rig.Recall(ctx, omen)
},
```

## Status

Draft, format version 1. The first lexmechanic, for the Neural DSP Quad
Cortex, lives in [lexmechanics/quad-cortex](lexmechanics/quad-cortex).

## Contents

- [SPEC.md](SPEC.md): the contract: command shape, facets, the lexicon,
  enlistment, completion, exit status, consent.
- [CONTEXT.md](CONTEXT.md): the vocabulary.
- [docs/adr](docs/adr): why it's shaped this way.
- Package `lexmechanic`: the `Lexicon` and `Enlistment` types and their
  `Check` rules.
- `cmd/lexcheck`: checks lexicon and enlistment files:
  `go run github.com/nerdwave-nick/lexmechanic/cmd/lexcheck FILE.json…`
- [schema](schema): JSON Schemas of the lexicon and the enlistment, for
  readers in other languages. The tests keep them in agreement with `Check`.
- [examples](examples): the Quad Cortex lexmechanic's lexicon and
  enlistment, generated from a real nwcli command tree by
  `go run ./examples/gen -o examples`.

## Development

```sh
go vet ./... && go test -race ./...
```

## License

MIT

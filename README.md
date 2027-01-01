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
quad-cortex param enact 2B/8 3 0.75  # two facets: cell and index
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

## Status

Draft, format version 1. The Go package holds the contract's types and
rules. The SDK will follow, together with the first lexmechanic, for the
Neural DSP Quad Cortex: declare machine-spirits, and get the command line,
help, completion, lexicon and enlistment from the declaration.

## Contents

- [SPEC.md](SPEC.md): the contract: command shape, facets, the lexicon,
  enlistment, completion, exit status.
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

# lexmechanic

> *The law of the machine, written once and read by every servant.*

lexmechanic is a contract that lets small **helper** programs, each
controlling one device or service, describe themselves to the programs that
present and automate them: servitor's cogitator, logis, shell completion.

A helper stays an ordinary program with its own command line, in any
repository. It follows one command shape:

```sh
quad-cortex scene get            # → H
quad-cortex scene set G          # returns once the change is confirmed
quad-cortex mute set mic on      # a keyed state
quad-cortex preset next          # an action
quad-cortex watch                # state changes as JSON lines
```

It also prints a JSON **document** for `quad-cortex __lexmechanic`. The
document contains the helper's command tree as an
[nwcli](https://github.com/nerdwave-nick/nwcli) description, plus which
commands are states and which are actions. Help texts, choices and
completion come from that one grammar, so they can't disagree. servitor can
turn a state into a rite's subject (read with `get`, set with `set`) and an
action into an edict.

## Status

Draft, format version 1. The Go SDK (declare domains, get the CLI, help,
completion, daemon socket and document for free) will follow, together with
the first helper, for the Neural DSP Quad Cortex.

## Contents

- [SPEC.md](SPEC.md): the contract: command shape, document, completion, exit
  status, watch.
- [CONTEXT.md](CONTEXT.md): the vocabulary.
- [docs/adr](docs/adr): why it's shaped this way.
- [schema/lexmechanic.schema.json](schema/lexmechanic.schema.json): JSON
  Schema for documents.
- [schema/check.py](schema/check.py): checks a document against the schema
  and the rules the schema can't express (paths exist, `set` takes the right
  operands, reserved names). It needs `python3-jsonschema`.
- [examples/quad-cortex.json](examples/quad-cortex.json): a complete document,
  generated from a real nwcli command tree.

## License

MIT

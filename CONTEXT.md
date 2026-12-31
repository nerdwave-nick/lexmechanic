# lexmechanic

The words below are the vocabulary of lexmechanic. [SPEC.md](SPEC.md) uses
them with these meanings.

## Programs

**Helper**:
A program that controls one thing, such as a device, a service or a mode of
the machine, and follows the lexmechanic contract. Each helper is its own
program with its own command-line interface, and may keep a daemon of its
own.

**Consumer**:
A program that reads helpers' documents and runs their commands: servitor,
logis, a shell's completion.

**Document**:
The JSON object a helper prints for `__lexmechanic`: its name, its command
tree (as an nwcli description) and which of its commands are domains, state
verbs and actions.

## What a helper offers

**Domain**:
One area a helper controls, such as a scene, a mute or a preset. A
top-level command of the helper.

**State**:
The current value of a domain, read with the `get` verb and, when it can be
changed, set with the `set` verb. A state whose possible values are listed
is what servitor calls a set of aspects.

**Keyed state**:
A state with one value per key, such as a mute per row. Its verbs take the
key as their first operand.

**Key**:
The operand that selects one value of a keyed state.

**Value**:
What a state is or becomes. Its kind and choices come from the operand that
carries it in the command tree.

**Action**:
A command of a domain that does something without being a state, such as
recalling the next preset.

**Verb**:
`get` or `set`: the reserved subcommands through which a state is read and
changed.

**Watch**:
The optional stream of state changes a helper prints for `watch`.

**Origin**:
Who caused a change, reported by `watch`: the controlled thing itself
(`unit`), this helper on a consumer's request (`consumer`), or something
else (`other`).

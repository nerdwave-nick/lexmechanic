# lexmechanic specification

Status: draft, format version 1

lexmechanic is a small contract between **helpers** (programs that control
something: a device, a service, a mode of the machine) and **consumers**
(programs that present or automate them, such as servitor's cogitator, logis
and shell completion). A helper describes what it can do in a JSON
**document** and follows a uniform command-line shape. A consumer reads the
document to offer help, completion and choices, and runs the helper's
commands to read and change state.

Helpers are separate programs. They don't link against consumers, they live
in any repository and they can be written in any language. Every term used
here is defined in [CONTEXT.md](CONTEXT.md), and the reasons for the main
decisions are in [docs/adr](docs/adr).

## 1. Conformance

**MUST**, **SHOULD** and **MAY** have their usual meanings.

A **conforming helper**:
- prints its document when run as `<helper> __lexmechanic` (Section 3);
- follows the command shape of Section 2 for every domain its document
  declares;
- answers `<helper> __complete …` with nwcli's completion protocol for the
  dynamic values its document names (Section 4);
- keeps the command contract of Section 5.

A helper MAY offer further commands. They appear in its document's command
tree, and consumers show them as plain commands without state semantics.

## 2. Command shape

A helper's commands are grouped into **domains**. A domain is a top-level
command. Its subcommands are its state's verbs and its actions:

| Command | Meaning |
|---|---|
| `<helper> <domain> get` | print the domain's current state |
| `<helper> <domain> set <value>` | change the state; returns once confirmed |
| `<helper> <domain> get <key>` | print a keyed state's current value for one key |
| `<helper> <domain> set <key> <value>` | change a keyed state for one key |
| `<helper> <domain> <action> [operands…]` | perform an action |
| `<helper> watch` | stream state changes (optional, Section 5.4) |
| `<helper> __lexmechanic` | print the document |
| `<helper> __complete <words…>` | completion (nwcli protocol) |

Examples, for a helper named `quad-cortex`:

```sh
quad-cortex scene get            # → H
quad-cortex scene set G
quad-cortex mute get mic         # → off
quad-cortex mute set mic on
quad-cortex preset next          # an action
```

**Reserved names.** `get`, `set` and `watch` MUST NOT be used as action
names, `watch` MUST NOT be a domain, and no command name MAY begin with `__`
except the two above. A helper MUST refuse to start if its own declaration
breaks these rules, so ambiguity is rejected when the helper is built rather
than guessed at run time.

**Explicit verbs.** States are always read with `get` and changed with
`set`. A bare `<helper> <domain>` is not a read. It MAY print the domain's
help.

## 3. The document

`<helper> __lexmechanic` prints one JSON object on stdout and exits 0. It
MUST NOT contact the device, a daemon or the network, and SHOULD return
within 50 ms, because consumers call it during interactive completion. It
MUST be the same for every call by the same build with the same
configuration, so consumers may cache it until the helper's executable or
configuration changes.

```json
{
  "lexmechanic": 1,
  "helper": {
    "name": "quad-cortex",
    "title": "Quad Cortex",
    "version": "0.1.0"
  },
  "cli": { "nwcli": 1, "command": { "name": "quad-cortex", "summary": "…", "commands": [ … ] } },
  "domains": [
    { "path": ["scene"],  "state": { "get": ["scene", "get"], "set": ["scene", "set"] } },
    { "path": ["mute"],   "state": { "get": ["mute", "get"],  "set": ["mute", "set"], "keyed": true } },
    { "path": ["preset"], "state": { "get": ["preset", "get"], "set": ["preset", "set"] },
      "actions": [ ["preset", "next"], ["preset", "previous"] ] }
  ]
}
```

| Field | Meaning |
|---|---|
| `lexmechanic` | format version, `1` |
| `helper.name` | the program's command name |
| `helper.title` | a human name, optional |
| `helper.version` | the helper's version, optional |
| `cli` | the helper's command tree as an nwcli description ([nwcli README](https://github.com/nerdwave-nick/nwcli#machine-readable-description)) |
| `domains[].path` | the domain's command in `cli` |
| `domains[].state` | the domain's state, optional: `get` and `set` are command paths in `cli`; `keyed` says the state has one value per key |
| `domains[].actions` | command paths in `cli` that are actions, optional |

**The command tree is the single source of names and texts.** Titles,
summaries, descriptions and examples of domains and actions are the ones in
`cli`. The document doesn't repeat them.

**Values come from the grammar.** In `cli`:
- An unkeyed state's `set` command has one operand: the value.
- A keyed state's `get` command has one operand, the key. Its `set` command
  has two typed positions: key, then value.
- An operand's value kind says what a consumer can offer:
  - `choice` lists the values;
  - `dynamic` names a completer to ask through `__complete`;
  - `free` accepts anything.
- A read-only state has no `set`. Its possible values MAY be declared on the
  `get` command's description; otherwise consumers treat them as open.

Every path in `domains` MUST exist in `cli`. Every `set` MUST have the
operands described above. A consumer MUST ignore fields it doesn't know.

## 4. Completion

Dynamic values are listed by the helper itself, so they can depend on
configuration and live state (presets on the unit, names from a mapping
file). A consumer asks with nwcli's completion protocol:

```
$ quad-cortex __complete mute set ''
mic	Microphone (row 2B)
1A
1B
:4
```

- Each line holds a candidate, optionally followed by a tab and a
  description.
- The last line is `:<directive>`, as nwcli documents it.
- Completion MAY contact the helper's daemon. It SHOULD answer within 200 ms
  and MUST answer from its last known state rather than block when the
  device is unreachable.

## 5. Command contract

### 5.1 Exit status

| Status | Meaning |
|---|---|
| 0 | done |
| 1 | failed: nothing changed, or the helper can't tell (message on stderr) |
| 2 | usage error |
| 3 | unconfirmed: the change may or may not have happened; the consumer MUST NOT blindly retry |

### 5.2 Reading

`get` prints exactly the current value, as one line, and exits 0. For a
state with a `choice` value it prints one of the choices. When the value
can't be read, it exits non-zero and prints nothing on stdout.

### 5.3 Changing

`set` and actions return only once the helper knows the outcome. For a state,
that means it has seen the new value confirmed, so an immediate `get` returns
it. They print nothing on stdout on success. Messages go to stderr.

A `set` to the value the state already has succeeds and changes nothing.

### 5.4 Watching

`<helper> watch`, when offered, prints the current value of every state, then
one JSON object per line for every change, until interrupted:

```json
{"domain": ["scene"], "value": "G", "origin": "unit", "time": "2027-01-01T12:00:00Z"}
{"domain": ["mute"], "key": "mic", "value": "on", "origin": "consumer"}
```

- `origin` is optional. It is one of `unit` (changed on the controlled thing
  itself), `consumer` (changed through this helper) or `other` (changed by
  something else).
- `time` is optional.
- A consumer MUST ignore unknown fields and domains.

## 6. Consumers (informative)

How servitor can use a document:
- **A state whose values are known** maps onto a rite of aspects:
  - each value becomes an aspect;
  - `get` becomes a machine-spirit's scan;
  - `set` becomes its enact words, with `{{omen}}` as the value.

  A rite could reference a state, and servitor fills in both commands.
  Rollback and proving work as for any machine-spirit.
- **An action** maps onto an edict, with its operands as inscriptions.
- **The cogitator** shows domains, their help texts and the choices from
  the grammar and from `__complete`.

How servitor references a state in a rite is servitor's decision and not
part of this format.

## 7. Open questions

1. Key vocabulary: plain English, as in this draft, or servitor's tongue
   (aspects, inscriptions)?
2. Discovery: how consumers find helpers (`PATH` naming, a registration
   directory, configuration). Deliberately left open.
3. Typed values beyond nwcli's kinds, such as numbers with a range and step.
4. States with more than one key.
5. Whether `watch` should be part of the document (its output fields), so
   consumers can validate it.

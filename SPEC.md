# lexmechanic specification

Status: draft, format version 1

A **lexmechanic** is a program that holds dominion over one thing: a
device, a service, a mode of the machine. It speaks a fixed command shape
and can recite its **lexicon**: a JSON account of its **machine-spirits**,
the **omens** they show and the **incantations** it knows. **Cogitators**
read lexicons and speak a lexmechanic's commands. servitor and its
cogitator, logis and shell completion are cogitators.

A lexmechanic is its own program, in any repository and any language. It
isn't a plugin; a cogitator only runs its commands. The vocabulary is
servitor's wherever servitor already has the word ([CONTEXT.md](CONTEXT.md)).
The reasons behind the main decisions are in [docs/adr](docs/adr).

## 1. Conformance

**MUST**, **SHOULD** and **MAY** have their usual meanings.

A conforming lexmechanic:
- speaks the command shape of Section 2 for every machine-spirit its
  lexicon names;
- expounds its lexicon (Section 3) and can enlist and delist itself
  (Section 4);
- answers `__complete` with nwcli's completion protocol (Section 5);
- keeps the command contract of Section 6.

A lexmechanic MAY know further commands. They appear in its command tree,
and cogitators show them as plain commands.

## 2. Command shape

A lexmechanic's top-level commands are its **machine-spirits** and the
`lex` namespace. A machine-spirit's subcommands are `scan`, `enact` and
its incantations:

| Command | Meaning |
|---|---|
| `<lm> <spirit> scan [<facet>…]` | print the omen the machine-spirit shows |
| `<lm> <spirit> enact [<facet>…] <omen>` | bring it into an omen; returns once confirmed |
| `<lm> <spirit> <incantation> [<operand>…]` | speak an incantation |
| `<lm> lex expound` | print the lexicon (Section 3) |
| `<lm> lex enlist [--state DIR]` | enlist with servitor (Section 4) |
| `<lm> lex delist [--state DIR]` | withdraw the enlistment |
| `<lm> lex completion <shell>` | print the shell completion script, optional |
| `<lm> lex serve` | run the lexmechanic's daemon, optional (Section 6.4) |
| `<lm> __complete <word>…` | completion (Section 5) |

For the Quad Cortex lexmechanic:

```sh
quad-cortex scene scan                  # → H
quad-cortex scene enact G
quad-cortex mute scan 2B                # → off       one facet: the row
quad-cortex mute enact 2B on
quad-cortex param scan 2A/4 threshold   # → -63       two facets: cell, parameter
quad-cortex param enact 2A/4 threshold -63
quad-cortex preset next                 # an incantation
quad-cortex lex enlist
```

**Facets.** A machine-spirit can show one omen, or one per combination of
facets: a mute per row, a parameter per cell and name. The lexmechanic
decides how many facets each machine-spirit has:
- `scan` takes exactly the facets, as typed operand positions;
- `enact` takes the same positions, followed by the omen.

Every combination of facets acts as its own machine-spirit (for servitor,
`quad-cortex/param/2A/4/threshold`).

**Reserved names.** `lex` is never a machine-spirit. `scan` and `enact` are
never incantations. No command begins with `__` except `__complete`. A
lexmechanic MUST refuse to start if its own command tree breaks these
rules, so a name means one thing and is never guessed at run time.

**Explicit verbs.** A machine-spirit is read only with `scan` and changed
only with `enact`. A bare `<lm> <spirit>` MAY print its help.

**Flags.** `enact` and the incantations MAY take `--consent` and
`--foresee`; Section 6.5 says when they must. Both are switches. `scan` takes
neither.

A machine-spirit without `scan` cannot be read, as in servitor. One without
`enact` can only be read.

## 3. The lexicon

`<lm> lex expound` prints the lexicon as one JSON object on stdout and exits
0. It MUST NOT touch the device, a daemon or the network, and SHOULD finish
within 50 ms: cogitators ask for it while completing. It MUST be the same
for every call by the same binary with the same configuration.

```json
{
  "lexmechanic": 1,
  "name": "quad-cortex",
  "title": "Quad Cortex",
  "version": "0.1.0",
  "cli": { "nwcli": 1, "command": { "name": "quad-cortex", "commands": [ … ] } },
  "machine-spirits": [
    { "path": ["scene"],  "scan": ["scene", "scan"],  "enact": ["scene", "enact"] },
    { "path": ["preset"], "scan": ["preset", "scan"], "enact": ["preset", "enact"],
      "incantations": [["preset", "next"], ["preset", "previous"]],
      "sways": ["scene", "param"] },
    { "path": ["param"],  "scan": ["param", "scan"],  "enact": ["param", "enact"] },
    { "path": ["dirty"],  "scan": ["dirty", "scan"],
      "omens": { "kind": "choice", "choices": ["yes", "no"] } }
  ]
}
```

| Key | Meaning |
|---|---|
| `lexmechanic` | format version, `1` |
| `name` | the lexmechanic's command name |
| `title` | a human name, optional |
| `version` | the lexmechanic's own version, optional |
| `cli` | its command tree as an nwcli description ([nwcli](https://github.com/nerdwave-nick/nwcli#machine-readable-description)) |
| `machine-spirits[].path` | the machine-spirit's command in `cli` |
| `machine-spirits[].scan` | its `scan` command, optional |
| `machine-spirits[].enact` | its `enact` command, optional |
| `machine-spirits[].omens` | the omens of a machine-spirit without `enact`, as an nwcli value, optional |
| `machine-spirits[].incantations` | its incantation commands, optional |
| `machine-spirits[].sways` | the names of the machine-spirits it sways, optional |

**The command tree is the single source of names and texts.** Titles,
summaries, descriptions and examples come from `cli`; the lexicon doesn't
repeat them.

**Facets and omens come from the grammar:**
- `scan`'s operand positions are the facets: their names, their kinds and
  their choices or completers.
- `enact`'s positions are the same facets, in the same order, then one more:
  the omen.
- An omen's kind says what a cogitator can offer:
  - `choice` lists the omens;
  - `number` may give a range (`min`, `max`, `step`);
  - `dynamic` names a completer to ask through `__complete`;
  - `free` accepts anything.
- A machine-spirit with `scan` but no `enact` MAY declare its omens with
  `omens`. Without it, cogitators treat them as open.

**Sway.** A machine-spirit *sways* another when enacting it, or speaking one
of its incantations, may change the omen the other shows. Recalling a preset
brings its own scene, mutes and parameters; a mute changes none of those. A
lexmechanic SHOULD declare this in `sways`, by the names of the machine-spirits
swayed, whatever their facets. Sway passes on: if `preset` sways `scene` and
`scene` sways `mute`, then `preset` sways `mute`. No machine-spirit may sway
itself, directly or through others, so there is always an order in which each
is set after everything that sways it.

A cogitator that brings several machine-spirits into their omens MUST set each
one after those that sway it, and MUST NOT take a swayed one's earlier scan for
its present omen. The order its master wrote them in doesn't matter.

Sway doesn't tell that a machine-spirit makes others readable or unreadable,
such as a connection that can be paused: that depends on its omen. Its help
text SHOULD say so.

Every path in `machine-spirits` MUST exist in `cli`, and `scan` and `enact`
MUST have the operands above. A cogitator MUST ignore keys it doesn't know.

## 4. Enlistment

`<lm> lex enlist` tells servitor that the lexmechanic exists and what it
knows. It writes an **enlistment**, a JSON file named after the
lexmechanic, into the `lexmechanics` directory of servitor's state:

1. `$SERVITOR_STATE/lexmechanics/<name>.json`, if `SERVITOR_STATE` is an
   absolute path;
2. otherwise `$XDG_STATE_HOME/servitor/lexmechanics/<name>.json`, if
   `XDG_STATE_HOME` is an absolute path;
3. otherwise `~/.local/state/servitor/lexmechanics/<name>.json`.

`--state DIR` puts it into `DIR/lexmechanics` instead. `enlist` creates the
directory if needed, writes the file atomically (to a temporary file, then
renamed) and prints its path. Running it again replaces the enlistment.

```json
{
  "lexmechanic": 1,
  "enlisted": "2027-01-01T12:00:00Z",
  "binary": {
    "path": "/usr/bin/quad-cortex",
    "sha256": "9f8e…",
    "size": 9279994
  },
  "lexicon": { "lexmechanic": 1, "name": "quad-cortex", "…": "the full lexicon, as lex expound prints it" }
}
```

| Key | Meaning |
|---|---|
| `lexmechanic` | format version of the enlistment, `1` |
| `enlisted` | when it was written, RFC 3339 in UTC |
| `binary.path` | the absolute path of the executable that enlisted, with symlinks resolved |
| `binary.sha256` | the SHA-256 of that executable, lower-case hex |
| `binary.size` | its size in bytes |
| `lexicon` | the lexicon at the time of enlisting |

`<lm> lex delist` removes the lexmechanic's enlistment and succeeds if
there is none.

**What a cogitator can check without running anything:**
- **The format:** `lexmechanic` is a version it knows, in the enlistment
  and in the lexicon.
- **The binary:** it still exists at `binary.path`, with the same size (a
  cheap first check) and the same `sha256`. If not, the enlistment is
  *stale*: the cogitator MAY expound the lexicon afresh from the binary, or
  ask for a new `lex enlist`.
- **The name:** the file's name matches `lexicon.name`.

A cogitator MUST NOT run a binary whose hash no longer matches its
enlistment without telling its master.

## 5. Completion

Facets and omens of kind `dynamic` are listed by the lexmechanic itself, so
they can follow configuration and live state. A cogitator asks with nwcli's
completion protocol:

```
$ quad-cortex __complete bypass scan ''
2A/1	model 4003
2B/8	model 16005
:4
```

- Each line holds a candidate, optionally followed by a tab and a
  description.
- The last line is `:<directive>`, as nwcli documents.
- Completion MAY ask the lexmechanic's daemon. It SHOULD answer within
  200 ms, and MUST answer from what it last knew rather than block when the
  device can't be reached.

## 6. Command contract

### 6.1 Exit status

| Status | Meaning |
|---|---|
| 0 | done |
| 1 | failed: nothing changed, or the lexmechanic can't tell (message on stderr) |
| 2 | usage error |
| 3 | unconfirmed: the change may or may not have happened; the cogitator MUST NOT blindly speak it again |
| 4 | needs consent: nothing changed, and stdout holds the question (Section 6.5) |

### 6.2 scan

`scan` prints exactly the current omen, as one line, and exits 0. For a
`choice` omen it prints one of the choices, and for a `number` a decimal
number. When the omen can't be read, it exits non-zero and prints nothing on
stdout.

### 6.3 enact and incantations

`enact` and incantations return only once the lexmechanic knows the outcome.
For `enact` that means it has seen the new omen confirmed, so an immediate
`scan` shows it. On success they print nothing on stdout, except with
`--foresee` (Section 6.5); messages go to stderr.

Enacting the omen a machine-spirit already shows succeeds and changes
nothing.

### 6.4 Daemon

A lexmechanic that talks to slow hardware MAY keep a daemon, started with
`lex serve`, that holds the connection. Its other commands then ask the
daemon, in whatever way the lexmechanic chooses. The contract above still
holds for every command: `lex expound` never needs the daemon, and exit
statuses are the same. When no daemon runs, a command either performs the
work itself or fails with a message saying how to start the daemon.

After an upgrade, the daemon may still be the old program. A command MUST
NOT be performed by a daemon of another build: it fails with status 1, and a
message on stderr says to restart the daemon.

### 6.5 Consent

Some commands have a consequence their master should agree to first, such as
recalling a preset while the current one has unsaved changes. Such a command
asks instead of acting:

```
$ quad-cortex preset next
Recalling another preset discards the unsaved changes to "Lead".
$ echo $?
4
$ quad-cortex preset next --consent
```

- **Asking.** The command changes nothing, prints its question as one line on
  stdout and exits 4. It asks only when the consequence is real: with nothing
  to lose, it acts at once.
- **`--consent`** makes the command go ahead without asking. It then never
  exits 4. A command that may ask MUST take it.
- **`--foresee`** changes nothing and says what the command would do. It exits
  4 with the question where the command would ask. It fails as the command
  would, as far as that can be known. Otherwise it exits 0, and MAY print one
  line on stdout saying what would happen, worded so that it can't be taken
  for a report ("Would recall…"). Either way, a message on stderr SHOULD say
  that the command was only foreseen. With `--consent` as well, it foresees the
  command as if consent had been given. A command that may ask SHOULD take
  it, and a command that takes it MUST take `--consent`.

A lexmechanic never prompts by itself, because it can't know who spoke: a
terminal, a cogitator's window or a hotkey. Asking is the cogitator's part:
- On status 4 it puts the question to its master and speaks the command again
  with `--consent` only if they agree.
- If it can't ask, it takes that as a refusal and reports the question.
- It MUST NOT add `--consent` on its own, without having asked or having been
  told beforehand to consent.
- Before a sequence of commands it SHOULD foresee those that take `--foresee`
  and gather every consent first, so a refusal leaves nothing half done. What
  it foresaw may have changed by the time it speaks the command, so it MUST
  still be ready for status 4.

## 7. servitor (informative)

How servitor can use a lexicon:
- **A machine-spirit with known omens, for one combination of facets,** is
  exactly a servitor machine-spirit subject:
  - its omens are the aspects' omens;
  - `scan` (with the facets) is the auspex's scan;
  - `enact` (with the facets and `{{omen}}`) is the enact words;
  - `sways` tells in which order the rite's subjects are set.

  A rite could name the lexmechanic's machine-spirit, and servitor fills in
  the words. Proving and reversion work as for any machine-spirit.
- **An incantation** is a servitor incantation whose words servitor composes,
  with its operands as inscriptions.
- **servitor's cogitator** shows the machine-spirits, their help texts and
  their omens, taken from the grammar and from `__complete`.

- **Consent** is asked where the invocation can be answered: as text when a
  terminal attends, in the cogitator when it was invoked there, and otherwise
  through a window such as `logis --dmenu`. Where nothing can ask, or consent
  is refused, the invocation is reverted.

How a rite names a lexmechanic's machine-spirit is servitor's decision, not
part of this contract.

## 8. Open questions

1. Whether enlistments should carry a signature or only the hash.
2. How a cogitator learns of a lexmechanic that never enlisted, if at all.

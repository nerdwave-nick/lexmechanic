# lexmechanic

The words below are the vocabulary of lexmechanic. Where servitor already
has a word, it means the same here (servitor's CONTEXT.md is the
authority). [SPEC.md](SPEC.md) uses them with these meanings.

## The programs

**Lexmechanic**:
A program that holds dominion over one thing (a device, a service, a mode of
the machine), speaks the lexmechanic command shape and can recite its
lexicon. It is its own program and may keep a daemon of its own.

**Cogitator**:
A program that reads lexicons and speaks lexmechanics' commands: servitor
and its cogitator, logis, a shell's completion.

**Lexicon**:
The JSON account a lexmechanic gives of itself when asked to `lex expound`:
its name, its command tree (an nwcli description) and which of its commands
are machine-spirits, scans, enactments and incantations.

**Enlistment**:
The file `lex enlist` writes into servitor's state, in `lexmechanics/`: the
executable's path, hash and size, and the lexicon, so cogitators can find
the lexmechanic and tell whether what they know of it is stale.

## What a lexmechanic knows

**Machine-spirit**:
One thing a lexmechanic reads and sets: a scene, a mute, a preset. A
top-level command of the lexmechanic. As in servitor, it is read by its
scan and set by enacting an omen. One without a scan cannot be read.

**Omen**:
What a machine-spirit shows: the words its scan prints, and what `enact`
brings it into. Its kind and choices come from the command tree.

**Facet**:
One of the operands that select which instance of a machine-spirit is meant,
such as the row of a mute, or the cell and index of a parameter. A
machine-spirit has as many facets as its scan has operands. Each combination
of facets acts as its own machine-spirit.

**Scan**:
The subcommand that prints the omen a machine-spirit shows (for the given
facets).

**Enact**:
The subcommand that brings a machine-spirit into an omen (for the given
facets) and returns once the change is confirmed.

**Sway**:
A machine-spirit sways another when setting it may change the omen the other
shows, as a preset brings its own mutes. The lexicon declares it; cogitators
set what sways before what is swayed.

**Incantation**:
A subcommand of a machine-spirit that does something without being read or
set, such as recalling the next preset.

**Consent**:
The master's agreement to a consequence a command asks about before it
changes anything, such as discarding unsaved changes. Given with `--consent`.
The lexmechanic only asks; a cogitator puts the question to its master.

**Foresee**:
To say what a command would do, and whether it needs consent, without doing
it: `--foresee`. As in servitor, nothing is performed.

**Stale**:
An enlistment whose executable is gone or has changed since it enlisted.

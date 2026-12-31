# 3. The command tree is the single source of names and texts

Date: 2027-01-01

## Context

A helper's help pages, its shell completion and its lexmechanic document all
describe the same commands. Written separately, they drift apart.

## Decision

Helpers declare their command line with nwcli. The document embeds nwcli's
machine-readable description of that tree and adds only what the grammar
can't express: which commands are domains, state verbs and actions, and
whether a state is keyed. Names, help texts, value kinds, choices and
completer names come from the tree. Operands that mean different things (a
key, then a value) use nwcli's typed operand positions.

## Consequences

- Help, completion and the document can't disagree.
- The document's format depends on nwcli's description format, which is
  versioned on its own (`"nwcli": 1`).
- Helpers in other languages must produce the same description layout, or
  build their command line with nwcli.

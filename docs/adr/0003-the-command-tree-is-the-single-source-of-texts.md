# 3. The command tree is the single source of names and texts

Date: 2027-01-01

## Context

A lexmechanic's help pages, its shell completion and its lexicon all
describe the same commands. Written separately, they drift apart.

## Decision

Lexmechanics declare their command line with nwcli. The lexicon embeds
nwcli's machine-readable description of that tree and adds only what the
grammar can't say: which commands are machine-spirits, scans, enactments
and incantations, and the omens of a machine-spirit that can only be read.
Names, help texts, value kinds, choices, number ranges and completers come
from the tree. Facets and omens are nwcli's typed operand positions.

## Consequences

- Help, completion and the lexicon can't disagree.
- The lexicon's format depends on nwcli's description format, which is
  versioned on its own (`"nwcli": 1`).
- A lexmechanic in another language must produce the same description, or
  build its command line with nwcli.

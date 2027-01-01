# 5. Enlistment in servitor's state

Date: 2027-01-01

## Context

Cogitators must find lexmechanics and know whether what they know of them is
current. Scanning `PATH` is slow and finds unrelated programs, and asking
every candidate binary for its lexicon on every start is wasteful.

## Decision

A lexmechanic enlists itself with `lex enlist`: it writes
`lexmechanics/<name>.json` into servitor's state directory (`$SERVITOR_STATE`,
else `$XDG_STATE_HOME/servitor`, else `~/.local/state/servitor`, matching
servitor). The file holds the format version, the time, the executable's
resolved path, SHA-256 and size, and the full lexicon. `lex delist` removes
it. The contract's own commands live in the `lex` namespace.

## Consequences

- Cogitators discover lexmechanics by listing one directory, and can check
  staleness and compatibility without running anything.
- A lexmechanic that was rebuilt or moved must be enlisted again, or a
  cogitator refreshes its lexicon from the binary once it notices.
- Installing a lexmechanic means running `lex enlist` once, by hand or from
  packaging.

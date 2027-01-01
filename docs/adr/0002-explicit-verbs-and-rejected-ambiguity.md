# 2. Explicit verbs, and ambiguity is rejected

Date: 2027-01-01

## Context

The shortest command shape, `<lm> <spirit> [<omen>]`, makes a bare
machine-spirit a read and an omen a write. Incantations share that position,
so `preset next` could mean the incantation "next" or a preset named "next".

## Decision

A machine-spirit is read with `<spirit> scan` and changed with
`<spirit> enact`. `scan` and `enact` are never incantations, `lex` is never a
machine-spirit, and names beginning with `__` belong to the contract. A
lexmechanic whose command tree breaks these rules refuses to start.

## Consequences

- Every command has one meaning, and cogitators derive a machine-spirit's
  read and write without guessing.
- Commands are one word longer than the shortest form.

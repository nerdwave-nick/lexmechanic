# 2. Explicit verbs, and ambiguity is rejected

Date: 2027-01-01

## Context

The shortest command shape, `<helper> <domain> [<value>]`, makes a bare
domain a read and a value a write. Actions share the same position, so
`preset next` could mean the action "next" or a preset named "next".

## Decision

States are read with `<domain> get` and changed with `<domain> set`. `get`,
`set` and `watch` are reserved, and names beginning with `__` belong to the
contract. A helper whose declaration collides with these rules refuses to
start.

## Consequences

- Every command has one meaning, and consumers can derive a state's read and
  write without guessing.
- Commands are one word longer than the shortest form.

# 6. Asking for consent by exit status

Date: 2027-01-01

## Context

Recalling a preset on the Quad Cortex discards unsaved changes, so it should
be double-checked. But the same command is spoken from a shell, from
servitor's cogitator, and detached from logis or a hotkey, where no terminal
exists. A prompt inside the lexmechanic would hang or go unseen in most of
them, and its daemon has no terminal at all.

## Decision

A lexmechanic asks without prompting: it changes nothing, prints the question
and exits with status 4. The caller decides how to ask and repeats the command
with `--consent`. `--foresee` tells beforehand, without changing anything,
whether a command will ask.

In the Go SDK, `--consent` is on every command that changes something, while
`--foresee` is offered only where the handler declares that it supports it
(`Foresees`). A handler that ignored the flag would otherwise perform the
change it was only asked to foresee.

## Consequences

- Any caller can use it, including a plain script, and each asks in the way
  that fits it.
- A question is always safe to ignore, since nothing has happened yet.
- Between foreseeing and acting the state can change, so cogitators must
  handle status 4 even after foreseeing.
- Cogitators see from the lexicon which commands can be foreseen.

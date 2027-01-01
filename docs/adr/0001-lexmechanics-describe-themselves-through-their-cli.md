# 1. Lexmechanics describe themselves through their own command line

Date: 2027-01-01

## Context

servitor's cogitator, logis and shell completion should offer help,
completion and automation for small programs that control devices and
services. One option was plugins that cogitators load. Another was one
shared command-line interface hosting every adapter.

## Decision

Each lexmechanic is an independent program with its own command line, and
optionally its own daemon, in any repository and language. It describes
itself in a JSON lexicon that it prints for `lex expound`. Cogitators run
the lexmechanic's commands. They don't link against it.

## Consequences

- Lexmechanics and cogitators change and ship independently. A lexmechanic
  that crashes or hangs only affects its own commands.
- Speed is the lexmechanic's responsibility. One that talks to slow hardware
  keeps a resident daemon, so its commands answer quickly.
- The lexicon must be cheap to produce and stable, so cogitators can ask for
  it while completing and keep it.

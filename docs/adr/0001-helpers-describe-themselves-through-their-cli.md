# 1. Helpers describe themselves through their own command line

Date: 2027-01-01

## Context

servitor's cogitator, logis and shell completion should offer help,
completion and automation for small programs that control devices and
services. One option was plugins that consumers load. Another was one shared
command-line interface that hosts every adapter.

## Decision

Each helper is an independent program with its own command line, and
optionally its own daemon, in any repository and language. It describes
itself in a JSON document that it prints for `__lexmechanic`. Consumers run
the helper's commands. They don't link against it.

## Consequences

- Helpers and consumers can change and ship independently. A helper that
  crashes or hangs only affects its own commands.
- Speed is the helper's responsibility. A helper that talks to slow hardware
  keeps a resident daemon so its commands answer quickly.
- The document must be cheap to produce and stable, so consumers can call it
  during completion and cache it.

# quad-cortex

The lexmechanic of the Neural DSP Quad Cortex, running CorOS 4.2.0. It
controls the unit over USB, through
[go-quadcortex](https://github.com/nerdwave-nick/go-quadcortex), in the
[lexmechanic](../../SPEC.md) command shape, so servitor, logis and your shell
can use it.

```sh
quad-cortex scene scan                  # → H
quad-cortex scene enact G
quad-cortex preset next
quad-cortex mute enact mic on           # "mic" from your config
quad-cortex gate enact 2A off
quad-cortex bypass enact 2B/8 on
quad-cortex param enact 2A/4 threshold -63   # dB, as the unit shows it
quad-cortex param enact 1A/3 mode HP         # a label of a selector
quad-cortex param enact 1B/4 source 1A/7     # the sidechain follows the block at 1A/7
quad-cortex dirty scan                  # → no
quad-cortex connection enact paused     # release the unit for Cortex Control
```

## Machine-spirits

| Machine-spirit | Facets | Omens | Hardware |
|---|---|---|---|
| `scene` | | A–H | confirmed |
| `preset` | | position in the setlist, from 0; incantations `next`, `previous` | confirmed |
| `mute` | ROW | on, off (the row's output) | confirmed |
| `gate` | ROW | on, off (the row input's noise gate) | confirmed |
| `bypass` | CELL | on (bypassed), off (enabled) | confirmed |
| `param` | CELL, PARAMETER | its real value or label | confirmed |
| `dirty` | | yes, no (read only) | confirmed |
| `connection` | | active, paused (daemon only). While paused, nothing else can be read or set: in a servitor rite, make it an observance of what needs it, not a subject | confirmed |

Two things to know about `preset`:
- Recalling a preset discards unsaved changes to the live one, exactly as on
  the unit. When there are any, the command asks first: it changes nothing,
  prints the question and exits with status 4. Repeat it with `--consent` to
  go ahead, or add `--foresee` to only see what would happen. Muting a row
  counts as an unsaved change. Enacting the position that is already loaded
  does nothing.
- The unit reports unsaved changes up to 0.7 s after an edit. A recall within
  a second of a mute, gate, bypass or param command waits for that report, so
  it can't miss the change. An edit made on the unit itself in the instant
  before a recall can still go unnoticed.

### Parameters

The unit describes its own blocks, so `param` uses their names and real values.
Completion offers both: `quad-cortex param enact 2A/4 <TAB>` lists the
block's parameters with their ranges, and the next `<TAB>` the ends of the range
or the labels.

- A parameter goes by its name in lower case with dashes, such as
  `noise-reduction`, and with its sign spelled out, such as `oct-minus-1`. Where a block has several of one name, each gets its
  number: `pan-17`, `pan-25`. A number alone works too, counting from 0.
- A value is a plain number without its unit, as `scan` prints it: `-63`,
  not `-63dB` or `-63.0`. That way, servitor recognises what it set. The unit takes
  any value in the range; values turned to by hand are shown rounded.
- A selector takes its label exactly as shown, such as `LP`.
- A label that begins with a dash and a letter, such as `-Envelope`, needs `--`
  before the operands: `param enact -- 1A/3 mode -Envelope`.
- A sidechain SOURCE takes one of the sources the unit offers in the loaded
  preset: `"Input 1"`, `"Return 1/2"`, or a block by its cell, such as `1A/7`.
- Where the scale of a parameter isn't known, its value stays a number from 0 to
  1, and completion says so. In CorOS 4.2.0 that is a single one.

Until v0.2.2, `param` took an INDEX and a number from 0 to 1 for every parameter.
Rites written then need the real value now.

"Confirmed" means the operation was run against a unit with go-quadcortex. Inputs can't be muted directly on the
Quad Cortex, so mute the row the input runs through.

## Installing

On Arch Linux, pacman installs the program, the daemon's user unit, the udev
rule and the shell completions, as the package `lexmechanic-quad-cortex`:

```sh
cd packaging/arch
makepkg -si
```

Replug the unit, then, as your own user:

```sh
systemctl --user enable --now quad-cortex   # keep the unit connected
quad-cortex lex enlist                      # tell servitor
```

After an update, run `systemctl --user daemon-reload`, restart the daemon and
enlist again: servitor refuses a program that changed since it enlisted. Files
of an earlier installation by hand come before those of the package, so
remove `~/.local/bin/quad-cortex`,
`~/.config/systemd/user/quad-cortex.service` and
`/etc/udev/rules.d/70-quad-cortex.rules` if you have them.

### By hand

```sh
go build -o ~/.local/bin/quad-cortex .
quad-cortex lex enlist                  # tell servitor
quad-cortex lex completion fish > ~/.config/fish/completions/quad-cortex.fish
```

`/dev/hidraw*` is usually root-only. A udev rule gives the seat's user
access:

```sh
sudo cp contrib/70-quad-cortex.rules /etc/udev/rules.d/
sudo udevadm control --reload && sudo udevadm trigger
```

Then replug the unit.

## The daemon

Connecting to the unit takes about 2.3 s, so the lexmechanic keeps a
daemon that holds the connection:
- The daemon reconnects by itself when the unit is unplugged or turned off.
- Each command answers in milliseconds from the daemon's state, which the
  unit's own pushes keep current. That includes changes you make on the unit.
- While the unit is away, commands fail at once. The daemon looks for it
  again every 30 seconds at the latest, so it can take that long after you
  turn the unit on.
- After installing a new version, restart the daemon
  (`systemctl --user restart quad-cortex`, or stop it and start it again). Commands refuse to talk to a
  daemon of another build.
- Without a daemon, each command connects on its own and disconnects again.

```sh
quad-cortex lex serve                   # or the systemd user unit; the package brings its own
cp contrib/quad-cortex.service ~/.config/systemd/user/
systemctl --user daemon-reload && systemctl --user enable --now quad-cortex
```

The daemon listens on `$XDG_RUNTIME_DIR/quad-cortex.sock`, which only your
user can open. Commands must see the same `XDG_RUNTIME_DIR` to find it. Where
it isn't set, as in a cron job or some SSH sessions, they don't find the
daemon, try the unit directly and fail because the daemon holds it.

Every quad-cortex process takes an advisory lock on the unit's hidraw node
for as long as it holds a session. A direct command therefore never talks to
the unit while the daemon does. It fails with "another quad-cortex holds the
unit" instead.

Only one program should talk to the unit at a time. Before opening Cortex
Control, run `quad-cortex connection enact paused`. The daemon then closes
its session and releases the unit. `quad-cortex connection enact active`
takes it back.

## Aliases

Give rows and cells your own names in `$XDG_CONFIG_HOME/quad-cortex/config.json`
(or `~/.config/quad-cortex/config.json`, or the file `$QUAD_CORTEX_CONFIG`
names):

```json
{"rows": {"mic": "2B"}, "cells": {"drive": "1A/3"}}
```

Aliases work wherever a row or cell is expected, and completion offers them.
The daemon reads the file when it starts.

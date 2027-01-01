package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"strconv"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/lexmechanic"
	"github.com/nerdwave-nick/nwcli"
)

// version is set at build time: -ldflags "-X main.version=…".
var version = "0.1.0-dev"

// program declares the Quad Cortex lexmechanic over a rig and a config.
func program(r *rig, cfg *config) *lexmechanic.Program {
	row := lexmechanic.Facet{Name: "ROW", Value: lexmechanic.Dynamic("rows")}
	cell := lexmechanic.Facet{Name: "CELL", Value: lexmechanic.Dynamic("cells")}
	onOff := lexmechanic.Choice("on", "off")

	// with runs fn against the connected unit and maps the library's
	// uncertain outcome onto lexmechanic's.
	with := func(ctx context.Context, fn func(device) error) error {
		d, err := r.device(ctx)
		if err != nil {
			return err
		}
		if err := fn(d); err != nil {
			if errors.Is(err, quadcortex.ErrUnconfirmedWrite) {
				return fmt.Errorf("%w: %w", lexmechanic.ErrUnconfirmed, err)
			}
			return err
		}
		return nil
	}
	read := func(ctx context.Context, fn func(device) (string, error)) (string, error) {
		var out string
		err := with(ctx, func(d device) error {
			var err error
			out, err = fn(d)
			return err
		})
		return out, err
	}
	// edit is with for a change to the live preset. It writes nothing when
	// the unit already shows the omen: the unit answers no such write, which
	// would then be waited for in vain.
	edit := func(ctx context.Context, shows func(device) bool, fn func(device) error) error {
		return with(ctx, func(d device) error {
			if shows(d) {
				return nil
			}
			r.edited() // also now: another command may recall before fn returns
			defer r.edited()
			return fn(d)
		})
	}
	// recall loads the preset at the position target picks from the current
	// one. Recalling discards unsaved changes, so it asks for consent first
	// when there are any.
	recall := func(ctx context.Context, target func(now int) (int, error)) error {
		return with(ctx, func(d device) error {
			p := d.Preset()
			if p.Setlist == "" {
				return errors.New("the loaded preset's setlist is unknown")
			}
			pos, err := target(p.Position)
			if err != nil {
				return err
			}
			if pos == p.Position && lexmechanic.Foreseeing(ctx) {
				return lexmechanic.Foreseen("Would change nothing: that preset is already loaded.")
			}
			if pos == p.Position {
				return nil // already loaded: recalling again would discard unsaved changes
			}
			unsaved := false
			if !lexmechanic.Consented(ctx) {
				if unsaved, err = r.unsaved(ctx, d); err != nil {
					return err
				}
			}
			if unsaved {
				name := "the loaded preset"
				if n := d.PresetName(); n != "" {
					name = strconv.Quote(n)
				}
				return lexmechanic.NeedsConsent(fmt.Sprintf("Recalling another preset discards the unsaved changes to %s.", name))
			}
			if lexmechanic.Foreseeing(ctx) {
				return lexmechanic.Foreseen(fmt.Sprintf("Would recall the preset at position %d of %q.", pos, path.Base(p.Setlist)))
			}
			p.Position = pos
			return d.RecallPreset(ctx, p)
		})
	}
	recallOffset := func(delta int) func(context.Context, []string) error {
		return func(ctx context.Context, _ []string) error {
			return recall(ctx, func(now int) (int, error) {
				if now+delta < 0 {
					return 0, errors.New("already at the first preset")
				}
				return now + delta, nil
			})
		}
	}

	return &lexmechanic.Program{
		Name:    "quad-cortex",
		Title:   "Quad Cortex",
		Version: version,
		Summary: "Control a Neural DSP Quad Cortex (CorOS 4.2.0) over USB",
		Daemon:  &lexmechanic.Daemon{Direct: true, Run: r.Run},
		Spirits: []*lexmechanic.Spirit{
			{
				Name: "scene", Summary: "The active scene of the loaded preset",
				Sways: []string{"mute", "gate", "bypass", "param", "dirty"}, // kept per scene, or may be
				Omen:  lexmechanic.Choice("A", "B", "C", "D", "E", "F", "G", "H"), OmenName: "SCENE",
				Scan: func(ctx context.Context, _ []string) (string, error) {
					return read(ctx, func(d device) (string, error) { return d.Scene().String(), nil })
				},
				Enact: func(ctx context.Context, _ []string, omen string) error {
					s, err := quadcortex.ParseScene(omen)
					if err != nil {
						return err
					}
					return with(ctx, func(d device) error {
						if d.Scene() == s {
							return nil
						}
						return d.SetScene(ctx, s)
					})
				},
			},
			{
				Name: "preset", Summary: "The loaded preset's position in its setlist (from 0)",
				Sways: []string{"scene", "mute", "gate", "bypass", "param", "dirty"},
				Omen:  lexmechanic.Number(nwcli.AtLeast(0).Every(1)), OmenName: "POSITION",
				Scan: func(ctx context.Context, _ []string) (string, error) {
					return read(ctx, func(d device) (string, error) {
						p := d.Preset()
						if p.Setlist == "" {
							return "", errors.New("the loaded preset is unknown")
						}
						return strconv.Itoa(p.Position), nil
					})
				},
				Enact: func(ctx context.Context, _ []string, omen string) error {
					pos, err := integer("POSITION", omen)
					if err != nil {
						return err
					}
					return recall(ctx, func(int) (int, error) { return pos, nil })
				},
				Foresees: true,
				Incantations: []*lexmechanic.Incantation{
					{Name: "next", Summary: "Recall the next preset in the setlist", Run: recallOffset(1), Foresees: true},
					{Name: "previous", Summary: "Recall the previous preset in the setlist", Run: recallOffset(-1), Foresees: true},
				},
			},
			{
				Name: "mute", Summary: "A row's output mute (inputs can't be muted directly; mute the row they run through)",
				Facets: []lexmechanic.Facet{row}, Omen: onOff, OmenName: "STATE", Sways: []string{"dirty"},
				Scan: func(ctx context.Context, f []string) (string, error) {
					rw, err := cfg.row(f[0])
					if err != nil {
						return "", err
					}
					return read(ctx, func(d device) (string, error) { return onOffText(d.OutputMuted(rw)), nil })
				},
				Enact: func(ctx context.Context, f []string, omen string) error {
					rw, err := cfg.row(f[0])
					if err != nil {
						return err
					}
					return edit(ctx, func(d device) bool { return d.OutputMuted(rw) == (omen == "on") },
						func(d device) error { return d.SetOutputMuted(ctx, rw, omen == "on") })
				},
			},
			{
				Name: "gate", Summary: "A row input's noise gate",
				Facets: []lexmechanic.Facet{row}, Omen: onOff, OmenName: "STATE", Sways: []string{"dirty"},
				Scan: func(ctx context.Context, f []string) (string, error) {
					rw, err := cfg.row(f[0])
					if err != nil {
						return "", err
					}
					return read(ctx, func(d device) (string, error) { return onOffText(d.NoiseGate(rw)), nil })
				},
				Enact: func(ctx context.Context, f []string, omen string) error {
					rw, err := cfg.row(f[0])
					if err != nil {
						return err
					}
					return edit(ctx, func(d device) bool { return d.NoiseGate(rw) == (omen == "on") },
						func(d device) error { return d.SetNoiseGate(ctx, rw, omen == "on") })
				},
			},
			{
				Name: "bypass", Summary: "Whether a block is bypassed (on) or enabled (off)",
				Facets: []lexmechanic.Facet{cell}, Omen: onOff, OmenName: "STATE", Sways: []string{"dirty"},
				Scan: func(ctx context.Context, f []string) (string, error) {
					c, err := cfg.cell(f[0])
					if err != nil {
						return "", err
					}
					return read(ctx, func(d device) (string, error) {
						b, ok := d.Block(c)
						if !ok {
							return "", fmt.Errorf("no block at %v", c)
						}
						return onOffText(b.Bypassed), nil
					})
				},
				Enact: func(ctx context.Context, f []string, omen string) error {
					c, err := cfg.cell(f[0])
					if err != nil {
						return err
					}
					return edit(ctx, func(d device) bool { b, ok := d.Block(c); return ok && b.Bypassed == (omen == "on") },
						func(d device) error { return d.SetBypass(ctx, c, omen == "on") })
				},
			},
			{
				Name: "param", Summary: "A block parameter, normalized to 0..1 (unconfirmed on hardware)",
				Facets: []lexmechanic.Facet{cell, {Name: "INDEX", Value: lexmechanic.Number(nwcli.Between(0, 63).Every(1))}},
				Omen:   lexmechanic.Number(nwcli.Between(0, 1)), OmenName: "VALUE", Sways: []string{"dirty"},
				Scan: func(ctx context.Context, f []string) (string, error) {
					c, index, err := cellIndex(cfg, f)
					if err != nil {
						return "", err
					}
					return read(ctx, func(d device) (string, error) {
						b, ok := d.Block(c)
						if !ok {
							return "", fmt.Errorf("no block at %v", c)
						}
						v, ok := b.Params[index]
						if !ok {
							return "", fmt.Errorf("the block at %v has no parameter %d", c, index)
						}
						// Parameters travel as float32: print the shortest
						// decimal that reads back as the same float32, so
						// `enact … 0.1` scans as 0.1.
						return strconv.FormatFloat(v, 'f', -1, 32), nil
					})
				},
				Enact: func(ctx context.Context, f []string, omen string) error {
					c, index, err := cellIndex(cfg, f)
					if err != nil {
						return err
					}
					v, err := strconv.ParseFloat(omen, 64)
					if err != nil {
						return err
					}
					return edit(ctx, func(d device) bool {
						b, _ := d.Block(c)
						now, ok := b.Params[index]
						return ok && float32(now) == float32(v)
					}, func(d device) error { return d.SetParameter(ctx, c, index, v) })
				},
			},
			{
				Name: "dirty", Summary: "Whether the live preset has unsaved changes",
				Omen: lexmechanic.Choice("yes", "no"),
				Scan: func(ctx context.Context, _ []string) (string, error) {
					return read(ctx, func(d device) (string, error) {
						if d.Dirty() {
							return "yes", nil
						}
						return "no", nil
					})
				},
			},
			{
				Name: "connection", Summary: "The USB connection; paused releases the unit, e.g. for Cortex Control (daemon only)",
				Omen: lexmechanic.Choice("active", "paused"), OmenName: "STATE",
				Scan: func(context.Context, []string) (string, error) {
					if r.isPaused() {
						return "paused", nil
					}
					return "active", nil
				},
				Enact: func(ctx context.Context, _ []string, omen string) error {
					return r.setPaused(ctx, omen == "paused")
				},
			},
		},
		Completers: map[string]nwcli.Completer{
			"rows":  rowCompleter(r, cfg),
			"cells": cellCompleter(r, cfg),
		},
	}
}

func onOffText(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func cellIndex(cfg *config, f []string) (quadcortex.Cell, int, error) {
	c, err := cfg.cell(f[0])
	if err != nil {
		return quadcortex.Cell{}, 0, err
	}
	index, err := integer("INDEX", f[1])
	if err != nil {
		return quadcortex.Cell{}, 0, err
	}
	return c, index, nil
}

// integer reads a whole number, also written as a decimal (3 or 3.0), as
// the SDK's number check accepts both.
func integer(name, s string) (int, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != math.Trunc(f) || math.Abs(f) > math.MaxInt32 {
		return 0, usageError(fmt.Sprintf("%s %q is not a whole number", name, s))
	}
	return int(f), nil
}

// usageError is an argument the handlers reject; it exits with status 2.
type usageError string

func (e usageError) Error() string        { return string(e) }
func (e usageError) Is(target error) bool { return target == lexmechanic.ErrUsage }

// rowCompleter offers the four rows and the row aliases. It never waits for
// the unit.
func rowCompleter(r *rig, cfg *config) nwcli.Completer {
	return func(nwcli.Context) ([]nwcli.Candidate, nwcli.Directive) {
		var out []nwcli.Candidate
		for _, rw := range []quadcortex.Row{quadcortex.Row1A, quadcortex.Row1B, quadcortex.Row2A, quadcortex.Row2B} {
			out = append(out, nwcli.Candidate{Value: rw.String()})
		}
		for _, alias := range sortedKeys(cfg.rows) {
			out = append(out, nwcli.Candidate{Value: alias, Description: "row " + cfg.rows[alias].String()})
		}
		return out, nwcli.NoFiles | nwcli.KeepOrder
	}
}

// cellCompleter offers the cell aliases and, when connected, the occupied
// cells with their model. It never waits for the unit.
func cellCompleter(r *rig, cfg *config) nwcli.Completer {
	return func(nwcli.Context) ([]nwcli.Candidate, nwcli.Directive) {
		var out []nwcli.Candidate
		for _, alias := range sortedKeys(cfg.cells) {
			out = append(out, nwcli.Candidate{Value: alias, Description: "cell " + cfg.cells[alias].String()})
		}
		if d := r.current(); d != nil {
			for _, b := range d.Blocks() {
				out = append(out, nwcli.Candidate{Value: b.Cell.String(), Description: fmt.Sprintf("model %d", b.Model)})
			}
		}
		return out, nwcli.NoFiles | nwcli.KeepOrder
	}
}

// Command gen writes the example lexicon and enlistment of a Quad Cortex
// lexmechanic, declared with this package's SDK, so the examples always
// match what the SDK and nwcli produce. The handlers are stubs: only the
// declaration matters here.
//
//	go run ./examples/gen -o examples
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"time"

	"github.com/nerdwave-nick/lexmechanic"
	"github.com/nerdwave-nick/nwcli"
)

func scan(context.Context, []string) (string, error) { return "", nil }
func enact(context.Context, []string, string) error  { return nil }
func incant(context.Context, []string) error         { return nil }

func candidates(nwcli.Context) ([]nwcli.Candidate, nwcli.Directive) { return nil, nwcli.NoFiles }

func main() {
	out := flag.String("o", "examples", "output directory")
	flag.Parse()

	row := lexmechanic.Facet{Name: "ROW", Value: lexmechanic.Dynamic("rows")}
	cell := lexmechanic.Facet{Name: "CELL", Value: lexmechanic.Dynamic("cells")}
	onOff := lexmechanic.Choice("on", "off")
	p := &lexmechanic.Program{
		Name: "quad-cortex", Title: "Quad Cortex", Version: "0.1.0",
		Summary:    "Control a Neural DSP Quad Cortex over USB",
		Daemon:     &lexmechanic.Daemon{},
		Completers: map[string]nwcli.Completer{"rows": candidates, "cells": candidates, "params": candidates, "values": candidates},
		Spirits: []*lexmechanic.Spirit{
			{Name: "scene", Summary: "The active scene of the loaded preset", Sways: []string{"mute", "gate", "bypass", "param", "dirty"},
				Omen: lexmechanic.Choice("A", "B", "C", "D", "E", "F", "G", "H"), OmenName: "SCENE", Scan: scan, Enact: enact},
			{Name: "preset", Summary: "The loaded preset's position in its setlist", Sways: []string{"scene", "mute", "gate", "bypass", "param", "dirty"},
				Omen: lexmechanic.Number(nwcli.AtLeast(0).Every(1)), OmenName: "POSITION", Scan: scan, Enact: enact, Foresees: true,
				Incantations: []*lexmechanic.Incantation{
					{Name: "next", Summary: "Recall the next preset in the setlist", Run: incant, Foresees: true},
					{Name: "previous", Summary: "Recall the previous preset in the setlist", Run: incant, Foresees: true},
				}},
			{Name: "mute", Summary: "A row's output mute; inputs can't be muted directly",
				Facets: []lexmechanic.Facet{row}, Omen: onOff, OmenName: "STATE", Scan: scan, Enact: enact, Sways: []string{"dirty"}},
			{Name: "gate", Summary: "A row input's noise gate",
				Facets: []lexmechanic.Facet{row}, Omen: onOff, OmenName: "STATE", Scan: scan, Enact: enact, Sways: []string{"dirty"}},
			{Name: "bypass", Summary: "Whether a block is bypassed",
				Facets: []lexmechanic.Facet{cell}, Omen: onOff, OmenName: "STATE", Scan: scan, Enact: enact, Sways: []string{"dirty"}},
			{Name: "param", Summary: "A block parameter, in its real unit",
				Facets: []lexmechanic.Facet{cell, {Name: "PARAMETER", Value: lexmechanic.Dynamic("params")}},
				Omen:   lexmechanic.Dynamic("values"), OmenName: "VALUE", Scan: scan, Enact: enact, Sways: []string{"dirty"}},
			{Name: "dirty", Summary: "Whether the live preset has unsaved changes",
				Omen: lexmechanic.Choice("yes", "no"), Scan: scan},
			{Name: "connection", Summary: "The USB connection; paused releases the unit for Cortex Control",
				Omen: lexmechanic.Choice("active", "paused"), OmenName: "STATE", Scan: scan, Enact: enact},
		},
	}
	lexicon, err := p.Lexicon()
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256([]byte("example binary"))
	enlistment := lexmechanic.Enlistment{
		Format:   lexmechanic.Format,
		Enlisted: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC),
		Binary:   lexmechanic.Binary{Path: "/usr/bin/quad-cortex", SHA256: hex.EncodeToString(sum[:]), Size: 9279994},
		Lexicon:  lexicon,
	}
	enlistmentFile := filepath.Join(*out, "state", "lexmechanics", "quad-cortex.json")
	if err := enlistment.Check(enlistmentFile); err != nil {
		panic(err)
	}
	write(filepath.Join(*out, "quad-cortex.lexicon.json"), lexicon)
	write(enlistmentFile, enlistment)
}

func write(path string, v any) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
}

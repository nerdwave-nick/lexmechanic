// Command gen writes the example lexicon and enlistment of the planned
// quad-cortex lexmechanic from a real nwcli command tree, so the examples
// always match what nwcli and this package produce.
//
//	go run ./examples/gen -o examples
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nerdwave-nick/lexmechanic"
	"github.com/nerdwave-nick/nwcli"
)

func choice(c ...string) nwcli.Value                { return nwcli.Value{Kind: nwcli.Choice, Choices: c} }
func dynamic(name string) nwcli.Value               { return nwcli.Value{Kind: nwcli.Dynamic, Completer: name} }
func number(r *nwcli.Range) nwcli.Value             { return nwcli.Value{Kind: nwcli.Number, Range: r} }
func pos(name string, v nwcli.Value) nwcli.Position { return nwcli.Position{Name: name, Value: v} }

func operands(ps []nwcli.Position) nwcli.Operands {
	if len(ps) == 0 {
		return nwcli.Operands{}
	}
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.Name
	}
	return nwcli.Operands{Usage: strings.Join(names, " "), Max: len(ps), Positions: ps}
}

// spirit builds a machine-spirit: scan takes the facets, enact the facets
// and then the omen.
func spirit(name, summary string, facets []nwcli.Position, omen nwcli.Position, incantations ...*nwcli.Command) *nwcli.Command {
	scan := &nwcli.Command{Name: lexmechanic.VerbScan, Summary: "Print the current omen", Operands: operands(facets)}
	enact := &nwcli.Command{Name: lexmechanic.VerbEnact, Summary: "Bring it into an omen; returns once confirmed",
		Operands: operands(append(append([]nwcli.Position{}, facets...), omen))}
	return &nwcli.Command{Name: name, Summary: summary, Commands: append([]*nwcli.Command{scan, enact}, incantations...)}
}

func entry(name string, enact bool, incantations ...string) lexmechanic.MachineSpirit {
	s := lexmechanic.MachineSpirit{Path: []string{name}, Scan: []string{name, lexmechanic.VerbScan}}
	if enact {
		s.Enact = []string{name, lexmechanic.VerbEnact}
	}
	for _, i := range incantations {
		s.Incantations = append(s.Incantations, []string{name, i})
	}
	return s
}

func main() {
	out := flag.String("o", "examples", "output directory")
	flag.Parse()

	row := pos("ROW", choice("1A", "1B", "2A", "2B"))
	cell := pos("CELL", dynamic("cells"))
	onOff := choice("on", "off")
	state := nwcli.Flag{Name: "state", Usage: "servitor's state `DIR`", Value: nwcli.Value{Kind: nwcli.Dir}}
	root := &nwcli.Command{Name: "quad-cortex", Summary: "Control a Neural DSP Quad Cortex over USB", Commands: []*nwcli.Command{
		spirit("scene", "The active scene of the loaded preset", nil, pos("SCENE", choice("A", "B", "C", "D", "E", "F", "G", "H"))),
		spirit("preset", "The loaded preset", nil, pos("PRESET", dynamic("presets")),
			&nwcli.Command{Name: "next", Summary: "Recall the next preset in the setlist"},
			&nwcli.Command{Name: "previous", Summary: "Recall the previous preset in the setlist"}),
		spirit("mute", "A row's output mute; inputs can't be muted directly", []nwcli.Position{row}, pos("STATE", onOff)),
		spirit("gate", "A row input's noise gate", []nwcli.Position{row}, pos("STATE", onOff)),
		spirit("bypass", "Whether a block is bypassed", []nwcli.Position{cell}, pos("STATE", onOff)),
		spirit("param", "A block parameter, normalized to 0..1",
			[]nwcli.Position{cell, pos("INDEX", number(nwcli.Between(0, 63).Every(1)))}, pos("VALUE", number(nwcli.Between(0, 1)))),
		{Name: "dirty", Summary: "Whether the live preset has unsaved changes", Commands: []*nwcli.Command{
			{Name: lexmechanic.VerbScan, Summary: "Print yes or no"},
		}},
		spirit("connection", "The USB connection; paused releases the unit for Cortex Control", nil, pos("STATE", choice("active", "paused"))),
		{Name: lexmechanic.Namespace, Summary: "The lexmechanic contract", Commands: []*nwcli.Command{
			{Name: "expound", Summary: "Print the lexicon as JSON"},
			{Name: "enlist", Summary: "Enlist with servitor", Flags: []nwcli.Flag{state}},
			{Name: "delist", Summary: "Withdraw the enlistment", Flags: []nwcli.Flag{state}},
		}},
	}}
	if err := root.Validate(); err != nil {
		panic(err)
	}

	dirty := entry("dirty", false)
	dirty.Omens = &nwcli.ValueDescription{Kind: "choice", Choices: []string{"yes", "no"}}
	lexicon := lexmechanic.Lexicon{
		Format: lexmechanic.Format, Name: "quad-cortex", Title: "Quad Cortex", Version: "0.1.0",
		CLI: root.Describe(),
		MachineSpirits: []lexmechanic.MachineSpirit{
			entry("scene", true), entry("preset", true, "next", "previous"), entry("mute", true), entry("gate", true),
			entry("bypass", true), entry("param", true), dirty, entry("connection", true),
		},
	}
	if err := lexicon.Check(); err != nil {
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

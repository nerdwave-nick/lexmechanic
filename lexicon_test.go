package lexmechanic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerdwave-nick/nwcli"
)

const (
	exampleLexicon    = "examples/quad-cortex.lexicon.json"
	exampleEnlistment = "examples/state/lexmechanics/quad-cortex.json"
)

func loadLexicon(t *testing.T) Lexicon {
	t.Helper()
	var l Lexicon
	data, err := os.ReadFile(exampleLexicon)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func loadEnlistment(t *testing.T) Enlistment {
	t.Helper()
	var e Enlistment
	data, err := os.ReadFile(exampleEnlistment)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// clone deep-copies through JSON, so a case can change anything.
func clone[T any](t *testing.T, v T) T {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func spirit(l *Lexicon, name string) *MachineSpirit {
	for i := range l.MachineSpirits {
		if l.MachineSpirits[i].Path[0] == name {
			return &l.MachineSpirits[i]
		}
	}
	return nil
}

// command returns a pointer into the lexicon's command tree.
func command(l *Lexicon, path ...string) *nwcli.CommandDescription {
	c := &l.CLI.Command
	for _, name := range path {
		found := false
		for i := range c.Commands {
			if c.Commands[i].Name == name {
				c, found = &c.Commands[i], true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return c
}

func TestExamplesFollowTheContract(t *testing.T) {
	l := loadLexicon(t)
	if err := l.Check(); err != nil {
		t.Fatal(err)
	}
	e := loadEnlistment(t)
	if err := e.Check(exampleEnlistment); err != nil {
		t.Fatal(err)
	}
	if facets := l.Facets(*spirit(&l, "param")); len(facets) != 2 || facets[0].Name != "CELL" || facets[1].Name != "PARAMETER" {
		t.Fatalf("param facets = %+v", facets)
	}
	if facets := l.Facets(*spirit(&l, "scene")); facets != nil {
		t.Fatalf("scene facets = %+v", facets)
	}
}

// lexiconCases break the example lexicon in one way each.
var lexiconCases = map[string]struct {
	breakIt func(*Lexicon)
	want    string
}{
	"missing enact command": {func(l *Lexicon) { spirit(l, "scene").Enact = []string{"scene", "nope"} }, `enact "scene nope" is not a command`},
	"reserved incantation": {func(l *Lexicon) {
		s := spirit(l, "preset")
		s.Incantations = append(s.Incantations, []string{"preset", "scan"})
	}, `incantation "preset scan" uses a reserved verb`},
	"lex as machine-spirit": {func(l *Lexicon) { l.MachineSpirits = append(l.MachineSpirits, MachineSpirit{Path: []string{"lex"}}) }, `"lex" is reserved`},
	"enact facets differ":   {func(l *Lexicon) { command(l, "param", "enact").Operands.Positions[1].Name = "IDX" }, "enact must take scan's facets [CELL PARAMETER]"},
	"enact facet kind": {func(l *Lexicon) {
		command(l, "param", "enact").Operands.Positions[1].Value = nwcli.ValueDescription{Kind: "free"}
	}, "same kinds as scan's"},
	"omens with enact": {func(l *Lexicon) {
		spirit(l, "scene").Omens = &nwcli.ValueDescription{Kind: "choice", Choices: []string{"A"}}
	}, "drop omens"},
	"wrong format":            {func(l *Lexicon) { l.Format = 2 }, "lexicon format 2"},
	"scan untyped operand":    {func(l *Lexicon) { p := command(l, "param", "scan").Operands; p.Positions = p.Positions[:1] }, "scan must type every operand"},
	"enact without positions": {func(l *Lexicon) { command(l, "scene", "enact").Operands = nil }, "enact must type its facets and omen"},
	"machine-spirit not a command": {func(l *Lexicon) {
		l.MachineSpirits = append(l.MachineSpirits, MachineSpirit{Path: []string{"ghost"}})
	}, `machine-spirit "ghost": not a command`},
	"incantation elsewhere": {func(l *Lexicon) {
		s := spirit(l, "preset")
		s.Incantations = append(s.Incantations, []string{"scene", "next"})
	}, "is outside the machine-spirit"},
	"nested machine-spirit path": {func(l *Lexicon) { spirit(l, "scene").Path = []string{"scene", "scan"} }, "one top-level command"},
	"reserved __ command": {func(l *Lexicon) {
		l.CLI.Command.Commands = append(l.CLI.Command.Commands, nwcli.CommandDescription{Name: "__secret"})
	}, `"__secret" uses the reserved prefix`},
	"root is another program": {func(l *Lexicon) { l.CLI.Command.Name = "other" }, `cli root "other" is not the lexmechanic`},
	"consent with a value": {func(l *Lexicon) {
		f := &command(l, "preset", "enact").Flags[0]
		f.Switch, f.Value = false, &nwcli.ValueDescription{Kind: "free"}
	}, "must be a switch"},
	"sways a stranger":  {func(l *Lexicon) { spirit(l, "mute").Sways = []string{"ghost"} }, `sways "ghost", which is no machine-spirit`},
	"sways twice":       {func(l *Lexicon) { spirit(l, "mute").Sways = []string{"dirty", "dirty"} }, `sways "dirty" twice`},
	"sways itself":      {func(l *Lexicon) { spirit(l, "mute").Sways = []string{"mute"} }, `"mute" sways itself`},
	"sways in a circle": {func(l *Lexicon) { spirit(l, "mute").Sways = []string{"preset"} }, `"scene" sways itself, directly or through others`},
	"scan with consent": {func(l *Lexicon) {
		c := command(l, "scene", "scan")
		c.Flags = append(c.Flags, nwcli.FlagDescription{Name: "consent", Switch: true})
	}, "can't take --consent"},
	"foresee without consent": {func(l *Lexicon) {
		c := command(l, "preset", "next")
		c.Flags = c.Flags[1:]
	}, "no --consent"},
}

func TestLexiconCheckCatchesBreakage(t *testing.T) {
	good := loadLexicon(t)
	for name, tc := range lexiconCases {
		l := clone(t, good)
		tc.breakIt(&l)
		err := l.Check()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestEnlistmentCheckCatchesBreakage(t *testing.T) {
	good := loadEnlistment(t)
	for name, tc := range map[string]struct {
		breakIt func(*Enlistment)
		file    string
		want    string
	}{
		"bad sha256":           {func(e *Enlistment) { e.Binary.SHA256 = "XYZ" }, "quad-cortex.json", "not 64 lower-case hex digits"},
		"relative binary path": {func(e *Enlistment) { e.Binary.Path = "relative/qc" }, "quad-cortex.json", "is not absolute"},
		"wrong file name":      {func(*Enlistment) {}, filepath.Join("lexmechanics", "other.json"), "must be named quad-cortex.json"},
		"no time":              {func(e *Enlistment) { e.Enlisted = time.Time{} }, "quad-cortex.json", "has no time"},
		"broken lexicon":       {func(e *Enlistment) { e.Lexicon.Format = 9 }, "quad-cortex.json", "lexicon: lexicon format 9"},
		"wrong format":         {func(e *Enlistment) { e.Format = 0 }, "quad-cortex.json", "enlistment format 0"},
		"negative size":        {func(e *Enlistment) { e.Binary.Size = -1 }, "quad-cortex.json", "is negative"},
	} {
		e := clone(t, good)
		tc.breakIt(&e)
		err := e.Check(tc.file)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	unnamed := clone(t, good)
	if err := unnamed.Check(""); err != nil {
		t.Errorf("without a file name the name rule doesn't apply: %v", err)
	}
}

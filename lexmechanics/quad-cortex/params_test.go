package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"math"
	"strings"
	"sync"
	"testing"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/nwcli"
)

// A made-up catalogue: a gate as in the specification, a filter with labels,
// repeated and hidden names, and parameters without a known scale.
const testModels = `<?xml version="1.0"?><Models><Category id="1" name="Test">
<Model id="16003" name="Simple Gate"><Parameter name="THRESHOLD" type="float" min="-90" max="0" skew="0.6" defaultValue="-60" steps="180" units="dB" min_string="OFF"/></Model>
<Model id="7" name="Filter">
 <Parameter name="CUT OFF" type="float" min="20" max="20000" skew="0.3" defaultValue="440" units="Hz"/>
 <Parameter name="MODE" type="switch" min="0" max="2" steps="3" stepNames="LP,BP,HP" defaultValue="0"/>
 <Parameter name="PAN" type="float" min="0" max="10" defaultValue="5"/>
 <Parameter name="PAN" type="float" min="0" max="10" defaultValue="5"/>
 <Parameter name="LEVEL" type="float" min="MIN_SECRET_DB" max="MAX_SECRET_DB" defaultValue="0" units="dB"/>
 <Parameter name="TRIG" type="switch" min="0" max="1" steps="2" hidden="true" defaultValue="0"/>
 <Parameter name="IR NAME" type="string"/>
</Model>
<Model id="8" name="Octaver">
 <Parameter name="OCT +1" type="float" min="0" max="10" defaultValue="5"/>
 <Parameter name="OCT -1" type="float" min="0" max="10" defaultValue="5"/>
 <Parameter name="DRY/WET" type="float" min="0" max="100" units="%" showAsInteger="true" defaultValue="50"/>
 <Parameter name="ATTACK" type="float" min="0" max="10" hidden="true"/>
 <Parameter name="ATTACK" type="float" min="0" max="10"/>
 <Parameter name="DEPTH" type="float" min="-0.80172" max="-0.1124"/>
 <Parameter name="INTERVAL" type="rotarySwitch" min="0" max="2" steps="3" stepNames="-13th,Root,13th"/>
 <Parameter name="BOOST" type="switch" min="0" max="1" steps="2"/>
</Model>
<Model id="9" name="Ducker">
 <Parameter name="SOURCE" type="comboBox" min="0" max="2" steps="3" stepNames="Off,In 1,R1C1" dynamic="true" defaultValue="0"/>
</Model>
</Category></Models>`

var testCatalogue = sync.OnceValues(func() (*quadcortex.Catalogue, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	w.WriteHeader(&tar.Header{Name: "ModelRepo.xml", Mode: 0o600, Size: int64(len(testModels))})
	w.Write([]byte(testModels))
	w.Close()
	z.Close()
	return quadcortex.ParseCatalogue(b.Bytes())
})

func (f *fakeDevice) Catalogue(context.Context) (*quadcortex.Catalogue, error) {
	if f.noCatalogue != nil {
		return nil, f.noCatalogue
	}
	return testCatalogue()
}

// withBlocks is a rig connected to a gate at 2A/4 and a filter at 1A/1.
func withBlocks(t *testing.T) (*rig, *config, *fakeDevice) {
	t.Helper()
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	if _, err := r.device(t.Context()); err != nil {
		t.Fatal(err)
	}
	d := c.last()
	gate, filter := quadcortex.Cell{Row: quadcortex.Row2A, Column: 3}, quadcortex.Cell{Row: quadcortex.Row1A, Column: 0}
	octaver := quadcortex.Cell{Row: quadcortex.Row1A, Column: 1}
	d.blocks[octaver] = block{Cell: octaver, Model: 8, Params: map[int]float64{0: 0.5, 1: 0.5, 2: 0.5, 3: 0.5, 4: 0.5, 5: 0.5, 6: 0, 7: 0}}
	d.blocks[gate] = block{Cell: gate, Model: 16003, Params: map[int]float64{0: 0.4855934, 1: 0}}
	d.blocks[filter] = block{Cell: filter, Model: 7, Params: map[int]float64{0: 0.5, 1: 0.5, 2: 0.5, 3: 0.25, 4: 0.502, 5: 0, 6: 0, 7: 0}}
	return r, cfg, d
}

func TestParamsAreRealValues(t *testing.T) {
	r, cfg, d := withBlocks(t)
	for _, s := range []struct{ cell, name, omen string }{
		{"2A/4", "threshold", "-63"}, {"2A/4", "threshold", "-63.5"}, {"2A/4", "threshold", "-90"}, {"2A/4", "threshold", "0"},
		{"2A/4", "0", "-12.345"}, {"1A/1", "cut-off", "440"}, {"1A/1", "cut-off", "20"}, {"1A/1", "cut-off", "20000"},
		{"1A/1", "cut-off", "12345.6"}, {"1A/1", "mode", "HP"}, {"1A/1", "mode", "LP"}, {"1A/1", "pan-2", "2.5"}, {"1A/1", "pan-3", "7.25"},
		{"1A/1", "level", "0.5"}, {"1A/1", "level", "0.1"}, {"1A/1", "trig", "1"}, {"1A/1", "7", "0.25"},
		{"1A/2", "oct-plus-1", "3"}, {"1A/2", "oct-minus-1", "4"}, {"1A/2", "dry-wet", "37"}, {"1A/2", "attack", "2"}, {"1A/2", "attack-3", "1"},
		{"1A/2", "depth", "-0.802"}, {"1A/2", "depth", "-0.112"}, {"1A/2", "depth", "-0.5"}, {"1A/2", "interval", "-13th"}, {"1A/2", "boost", "1"},
	} {
		if code, _, errOut := invoke(t, r, cfg, "param", "enact", s.cell, s.name, "--", s.omen); code != 0 {
			t.Errorf("%v: exit %d, %s", s, code, errOut)
			continue
		}
		if code, out, errOut := invoke(t, r, cfg, "param", "scan", s.cell, s.name); code != 0 || out != s.omen+"\n" {
			t.Errorf("%v shows %q, exit %d, %s", s, out, code, errOut)
		}
	}
	// -63 dB is what the owner reads at 0.486 on the unit.
	invoke(t, r, cfg, "param", "enact", "2A/4", "threshold", "--", "-63")
	b, _ := d.Block(quadcortex.Cell{Row: quadcortex.Row2A, Column: 3})
	if v := b.Params[0]; v < 0.4855 || v > 0.4857 {
		t.Errorf("-63 dB travels as %v", v)
	}
	writes := d.writes
	// A knob turned on the unit may not have been told, so it is written again.
	if code, _, _ := invoke(t, r, cfg, "param", "enact", "2A/4", "threshold", "-63"); code != 0 || d.writes != writes+1 {
		t.Error("what it seems to show already was not written")
	}
	if code, _, errOut := invoke(t, r, cfg, "param", "enact", "1A/2", "interval", "-13th"); code != 0 {
		t.Errorf("-13th without --: exit %d, %s", code, errOut)
	}
	// A negative value needs no "--".
	if code, _, errOut := invoke(t, r, cfg, "param", "enact", "2A/4", "threshold", "-60"); code != 0 {
		t.Errorf("-60 without --: exit %d, %s", code, errOut)
	}
}

// A sidechain source goes by the unit's own list for this preset, a block in
// it by its cell.
func TestSidechainSources(t *testing.T) {
	r, cfg, d := withBlocks(t)
	cell := func(row quadcortex.Row, col quadcortex.Column) quadcortex.Cell {
		return quadcortex.Cell{Row: row, Column: col}
	}
	at := cell(quadcortex.Row1B, 3)
	d.blocks[at] = block{Cell: at, Model: 9, Params: map[int]float64{0: 0}, Sources: map[int][]quadcortex.Source{0: {
		{Name: "Off"}, {Name: "Input 1"}, {Name: "Parametric-8", IsBlock: true, Cell: cell(quadcortex.Row1A, 6)},
		{Name: "Parametric-8", IsBlock: true, Cell: cell(quadcortex.Row1B, 2)}, {Name: "Gain", IsBlock: true, Cell: cell(quadcortex.Row1B, 0)}}}}
	for omen, wire := range map[string]float64{"Input 1": 0.25, "1A/7": 0.5, "1B/3": 0.75, "1B/1": 1, "Off": 0} {
		if code, _, errOut := invoke(t, r, cfg, "param", "enact", "1B/4", "source", omen); code != 0 {
			t.Errorf("%s: exit %d, %s", omen, code, errOut)
			continue
		}
		b, _ := d.Block(at)
		if _, out, _ := invoke(t, r, cfg, "param", "scan", "1B/4", "source"); out != omen+"\n" || b.Params[0] != wire {
			t.Errorf("%s: shows %q, travels as %v", omen, out, b.Params[0])
		}
	}
	for omen, want := range map[string]string{
		"Gain": "SOURCE is one of: Off, Input 1, 1A/7 (Parametric-8), 1B/3 (Parametric-8), 1B/1 (Gain)", "In 1": "SOURCE is one of", "0.5": "SOURCE is one of",
	} {
		if code, _, errOut := invoke(t, r, cfg, "param", "enact", "1B/4", "source", omen); code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("%s: exit %d, %s", omen, code, errOut)
		}
	}
	p := program(r, cfg)
	got, _ := p.Completers["values"](nwcli.Context{Operands: []string{"1B/4", "source"}})
	if len(got) != 5 || got[2] != (nwcli.Candidate{Value: "1A/7", Description: "Parametric-8"}) {
		t.Errorf("offered %+v", got)
	}
	// A value made for another list, and no list at all, are told and not guessed.
	d.blocks[at].Params[0] = 0.3
	if code, _, errOut := invoke(t, r, cfg, "param", "scan", "1B/4", "source"); code != 1 || !strings.Contains(errOut, "none of the sources") {
		t.Errorf("between two: exit %d, %s", code, errOut)
	}
	d.blocks[at].Params[0] = math.NaN()
	if code, _, errOut := invoke(t, r, cfg, "param", "scan", "1B/4", "source"); code != 1 || !strings.Contains(errOut, "try again in a moment") {
		t.Errorf("being read: exit %d, %s", code, errOut)
	}
	if code, _, errOut := invoke(t, r, cfg, "param", "enact", "1B/4", "source", "Input 1"); code != 0 {
		t.Errorf("set while being read: exit %d, %s", code, errOut)
	}
	delete(d.blocks[at].Sources, 0)
	for _, args := range [][]string{{"scan", "1B/4", "source"}, {"enact", "1B/4", "source", "Off"}} {
		if code, _, errOut := invoke(t, r, cfg, append([]string{"param"}, args...)...); code != 1 || !strings.Contains(errOut, "hasn't told which sources") {
			t.Errorf("no list, %q: exit %d, %s", args, code, errOut)
		}
	}
}

// A block added on the unit as a source is chosen moves the sources: the one
// meant is set all the same, or the outcome is told to be unsure.
func TestASourceThatMovesIsFollowed(t *testing.T) {
	at := quadcortex.Cell{Row: quadcortex.Row1B, Column: 3}
	gain := quadcortex.Source{Name: "Gain", IsBlock: true, Cell: quadcortex.Cell{Row: quadcortex.Row1B}}
	drive := quadcortex.Source{Name: "Drive", IsBlock: true, Cell: quadcortex.Cell{Row: quadcortex.Row1A}}
	for name, tc := range map[string]struct {
		after []quadcortex.Source
		code  int
	}{
		"moved":   {[]quadcortex.Source{{Name: "Off"}, {Name: "Input 1"}, drive, gain}, 0},
		"gone":    {[]quadcortex.Source{{Name: "Off"}, {Name: "Input 1"}}, 3},
		"unknown": {nil, 3},
		"as well": {[]quadcortex.Source{{Name: "Off"}, {Name: "Input 1"}, gain}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r, cfg, d := withBlocks(t)
			d.blocks[at] = block{Cell: at, Model: 9, Params: map[int]float64{0: 0},
				Sources: map[int][]quadcortex.Source{0: {{Name: "Off"}, {Name: "Input 1"}, gain}}}
			d.afterWrite = func() {
				b := d.blocks[at]
				b.Sources = map[int][]quadcortex.Source{0: tc.after}
				if tc.after == nil { // the preset is read anew, and the list is back later
					b.Sources = nil
				}
				d.blocks[at] = b
			}
			code, _, errOut := invoke(t, r, cfg, "param", "enact", "1B/4", "source", "1B/1")
			if code != tc.code {
				t.Fatalf("exit %d, want %d: %s", code, tc.code, errOut)
			}
			if code == 0 {
				if _, out, errOut := invoke(t, r, cfg, "param", "scan", "1B/4", "source"); out != "1B/1\n" {
					t.Errorf("shows %q %s", out, errOut)
				}
			}
		})
	}
	r, cfg, d := withBlocks(t)
	d.blocks[at] = block{Cell: at, Model: 9, Params: map[int]float64{0: 1}, Sources: map[int][]quadcortex.Source{0: {{Name: "Gain"}, {Name: "Gain"}}}}
	for _, args := range [][]string{{"scan", "1B/4", "source"}, {"enact", "1B/4", "source", "Gain"}} {
		if code, _, errOut := invoke(t, r, cfg, append([]string{"param"}, args...)...); code != 1 || !strings.Contains(errOut, "several sources") {
			t.Errorf("%q: exit %d, %s", args, code, errOut)
		}
	}
}

func TestParamsTurnedOnTheUnitAreRounded(t *testing.T) {
	r, cfg, d := withBlocks(t)
	d.blocks[quadcortex.Cell{Row: quadcortex.Row2A, Column: 3}].Params[0] = 0.48371236
	_, out, _ := invoke(t, r, cfg, "param", "scan", "2A/4", "threshold")
	shown := strings.TrimSpace(out)
	if len(shown) > len("-63.123") {
		t.Errorf("shows %q", shown)
	}
	if code, _, errOut := invoke(t, r, cfg, "param", "enact", "2A/4", "threshold", "--", shown); code != 0 {
		t.Errorf("what it shows can't be set: %s", errOut)
	}
}

func TestParamsRefuseWhatDoesNotFit(t *testing.T) {
	r, cfg, d := withBlocks(t)
	for _, tc := range []struct{ cell, name, omen, want string }{
		{"2A/4", "threshold", "3", "THRESHOLD goes from -90 to 0 dB, and 3 lies outside"},
		{"2A/4", "threshold", "-63dB", "write -63dB as -63"},
		{"2A/4", "threshold", "-63.0", "write -63.0 as -63"},
		{"2A/4", "threshold", "-63.12345", "at most 3 decimals"},
		{"2A/4", "threshold", "loud", `THRESHOLD takes a number from -90 to 0 dB, not "loud"`},
		{"2A/4", "gain", "1", `the Simple Gate at 2A/4 has no parameter "gain"; it has threshold`},
		{"1A/1", "mode", "lp", "MODE is one of: LP, BP, HP"},
		{"1A/1", "pan", "1", "it has cut-off, mode, pan-2, pan-3, level"},
		{"1A/1", "level", "-3", "from 0 to 1 (the unit doesn't tell its real scale)"},
		{"1A/1", "ir-name", "x", "not a value to read or set"},
		{"1A/1", "99", "1", `no parameter "99"`},
		{"2A/4", "threshold", "off", "write off as -90"},
		{"1A/2", "dry-wet", "37.5", "a whole number"},
		{"1A/2", "boost", "0.5", "BOOST is either 0 or 1"},
	} {
		writes := d.writes
		code, _, errOut := invoke(t, r, cfg, "param", "enact", tc.cell, tc.name, "--", tc.omen)
		if code != 2 || !strings.Contains(errOut, tc.want) || d.writes != writes {
			t.Errorf("%v: exit %d, %q", tc, code, errOut)
		}
	}
	if code, _, errOut := invoke(t, r, cfg, "param", "scan", "1B/1", "0"); code != 1 || !strings.Contains(errOut, "no block at 1B/1") {
		t.Errorf("empty cell: exit %d, %s", code, errOut)
	}
	// Without the catalogue a number would mean something else.
	d.noCatalogue = quadcortex.ErrDisconnected
	if code, _, errOut := invoke(t, r, cfg, "param", "enact", "2A/4", "0", "0.5"); code != 1 || !strings.Contains(errOut, "catalogue") {
		t.Errorf("no catalogue: exit %d, %s", code, errOut)
	}
}

func TestParamCompletion(t *testing.T) {
	r, cfg, _ := withBlocks(t)
	p := program(r, cfg)
	offered := func(name string, operands ...string) string {
		got, _ := p.Completers[name](nwcli.Context{Operands: operands})
		var out []string
		for _, c := range got {
			out = append(out, strings.TrimSpace(c.Value+" "+c.Description))
		}
		return strings.Join(out, "|")
	}
	if got := offered("cells"); !strings.Contains(got, "2A/4 Simple Gate") || !strings.Contains(got, "2B/8 model 16005") {
		t.Errorf("cells: %s", got)
	}
	for _, tc := range []struct {
		name     string
		operands []string
		want     string
	}{
		{"params", []string{"2A/4"}, "threshold from -90 to 0 dB"},
		{"params", []string{"1A/1"}, "cut-off from 20 to 20000 Hz|mode LP, BP, HP|pan-2 from 0 to 10|pan-3 from 0 to 10|level from 0 to 1 (the unit doesn't tell its real scale)"},
		{"params", []string{"1B/1"}, ""},
		{"values", []string{"2A/4", "threshold"}, "-90 lowest dB, shown as OFF|-60 default|0 highest dB"},
		{"values", []string{"1A/1", "mode"}, "LP|BP|HP"},
		{"values", []string{"1A/1", "level"}, ""},
		{"values", []string{"1A/1", "nothing"}, ""},
	} {
		if got := offered(tc.name, tc.operands...); got != tc.want {
			t.Errorf("%s %q: %s, want %s", tc.name, tc.operands, got, tc.want)
		}
	}
}

func TestParamLexiconStaysValid(t *testing.T) {
	r, cfg, _ := withBlocks(t)
	if _, err := program(r, cfg).Lexicon(); err != nil {
		t.Fatal(err)
	}
}

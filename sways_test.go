package lexmechanic

import (
	"slices"
	"strings"
	"testing"
)

func TestSwayPassesOn(t *testing.T) {
	l := &Lexicon{MachineSpirits: []MachineSpirit{
		{Path: []string{"mute"}}, {Path: []string{"scene"}, Sways: []string{"mute"}},
		{Path: []string{"preset"}, Sways: []string{"scene"}}, {Path: []string{"tuner"}}}}
	for name, want := range map[string][]string{"preset": {"mute", "scene"}, "scene": {"mute"}, "mute": nil, "tuner": nil, "ghost": nil} {
		if got := l.Swayed(name); !slices.Equal(got, want) {
			t.Errorf("%s sways %v, want %v", name, got, want)
		}
	}
}

func TestAProgramWhoseSpiritsSwayInACircleRefusesToStart(t *testing.T) {
	p := testProgram(newUnit())
	p.Spirits[0].Sways = []string{"mute"}
	if l, err := p.Lexicon(); err != nil || !slices.Equal(l.MachineSpirits[0].Sways, []string{"mute"}) {
		t.Fatalf("sways %v, %v", l.MachineSpirits, err)
	}
	p = testProgram(newUnit())
	p.Spirits[0].Sways, p.Spirits[1].Sways = []string{"mute"}, []string{"scene"}
	if _, err := p.Command(); err == nil || !strings.Contains(err.Error(), "sways itself") {
		t.Errorf("a circle: %v", err)
	}
}

package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/lexmechanic"
	"github.com/nerdwave-nick/nwcli"
)

// A block parameter travels as a number from 0 to 1. The unit's catalogue
// tells what it is called and which real value that stands for, so that is
// what param reads and sets: -63 (dB), "LP", and not 0.486. A parameter whose
// scale the catalogue doesn't tell keeps its 0 to 1.

// param is a parameter of a block in the grid: what the catalogue tells of it,
// and for one that chooses a sidechain source what it offers in this preset.
type param struct {
	quadcortex.ParamInfo
	sources []quadcortex.Source
}

// sourceName is how a source is written: a block by its cell, for several
// may have one name, and every other by the unit's name for it.
func sourceName(s quadcortex.Source) string {
	if s.IsBlock {
		return s.Cell.String()
	}
	return s.Name
}

// errNoSources tells that the unit has not sent what p offers.
func errNoSources(p param) error {
	return fmt.Errorf("the unit hasn't told which sources %s offers in this preset", p.Name)
}

// at is the source that the wire value v stands for.
func (p param) at(v float64) (string, error) {
	if len(p.sources) == 0 {
		return "", errNoSources(p)
	}
	if math.IsNaN(v) { // the list changed, and the value for it is being read
		return "", fmt.Errorf("the sources of %s just changed and are being read anew; try again in a moment", p.Name)
	}
	k, ok := quadcortex.Param{Value: v, Sources: p.sources}.Source()
	if !ok {
		return "", fmt.Errorf("%s stands at none of the sources it offers", p.Name)
	}
	name := sourceName(p.sources[k])
	if p.ambiguous(name) {
		return "", fmt.Errorf("%s offers several sources called %q", p.Name, name)
	}
	return name, nil
}

// ambiguous reports whether several sources go by name.
func (p param) ambiguous(name string) bool {
	n := 0
	for _, s := range p.sources {
		if sourceName(s) == name {
			n++
		}
	}
	return n > 1
}

// stands makes sure that the source just written is the one meant. It is
// written as a position in the unit's list, and when a block was added or
// removed on the unit a moment before, a new list is still to come: it is
// waited for, and the source written anew where it moved.
func (r *rig) stands(ctx context.Context, d device, c quadcortex.Cell, word, omen string) error {
	unsure := func(why error) error {
		return fmt.Errorf("%w: the sources changed while one was set: %w", lexmechanic.ErrUnconfirmed, why)
	}
	rewritten := false
	for until := time.Now().Add(r.relist); ; {
		over := time.Now().After(until)
		b, p, err := parameter(ctx, d, c, word)
		shown := ""
		if err == nil {
			shown, err = p.at(b.Params[p.Index])
		}
		switch {
		case err == nil && shown == omen:
			if over {
				return nil
			}
		case len(p.sources) == 0: // the preset is being read anew
			if over {
				return unsure(err)
			}
		case rewritten:
			return unsure(fmt.Errorf("%s moved again", omen))
		default:
			v, err := p.choose(omen)
			if err != nil { // it is offered no more
				return unsure(err)
			}
			if err := d.SetParameter(ctx, c, p.Index, v); err != nil {
				return err
			}
			rewritten, until = true, time.Now().Add(r.relist)
			continue
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", lexmechanic.ErrUnconfirmed, ctx.Err())
		case <-d.Done():
			return fmt.Errorf("%w: %w", lexmechanic.ErrUnconfirmed, d.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// choose is the wire value of the source written as omen.
func (p param) choose(omen string) (float64, error) {
	if len(p.sources) == 0 {
		return 0, errNoSources(p)
	}
	if p.ambiguous(omen) {
		return 0, fmt.Errorf("%s offers several sources called %q", p.Name, omen)
	}
	var told []string
	for k, s := range p.sources {
		if sourceName(s) == omen {
			return quadcortex.Param{Sources: p.sources}.EncodeSource(k)
		}
		if s.IsBlock {
			told = append(told, fmt.Sprintf("%v (%s)", s.Cell, s.Name))
		} else {
			told = append(told, s.Name)
		}
	}
	return 0, usageError(fmt.Sprintf("%s is one of: %s", p.Name, strings.Join(told, ", ")))
}

// parameter finds the parameter that word names, by its name or its index, in
// the block at c.
func parameter(ctx context.Context, d device, c quadcortex.Cell, word string) (b block, p param, err error) {
	if _, ok := d.Block(c); !ok {
		return b, p, fmt.Errorf("no block at %v", c)
	}
	cat, err := d.Catalogue(ctx)
	if err != nil {
		// Without it a value would mean something else than it does with it.
		return b, p, fmt.Errorf("the unit's catalogue of blocks can't be read: %w", err)
	}
	b, ok := d.Block(c) // as it is now: reading the catalogue may take a while
	if !ok {
		return b, p, fmt.Errorf("no block at %v", c)
	}
	m, _ := cat.Model(b.Model)
	index, err := strconv.Atoi(word)
	if err != nil {
		names := paramNames(m)
		index = slices.Index(names, word)
		if index < 0 {
			return b, p, usageError(fmt.Sprintf("%s has no parameter %q%s", blockName(m, c), word, known(m, names)))
		}
	}
	if _, ok := b.Params[index]; !ok {
		return b, p, usageError(fmt.Sprintf("%s has no parameter %q%s", blockName(m, c), word, known(m, paramNames(m))))
	}
	if index < len(m.Params) {
		p = param{ParamInfo: m.Params[index], sources: b.Sources[index]}
		if !p.Settable() {
			return b, p, usageError(fmt.Sprintf("%s of %s is not a value to read or set", p.Name, blockName(m, c)))
		}
		return b, p, nil
	}
	return b, param{ParamInfo: quadcortex.ParamInfo{Index: index, Name: "parameter " + strconv.Itoa(index)}}, nil
}

func blockName(m quadcortex.ModelInfo, c quadcortex.Cell) string {
	if m.Name == "" {
		return fmt.Sprintf("the block at %v", c)
	}
	return fmt.Sprintf("the %s at %v", m.Name, c)
}

// known lists the names a block's parameters go by, for an error message.
func known(m quadcortex.ModelInfo, names []string) string {
	var shown []string
	for i, p := range m.Params {
		if offered(p) {
			shown = append(shown, names[i])
		}
	}
	if len(shown) == 0 {
		return ""
	}
	return "; it has " + strings.Join(shown, ", ")
}

// paramNames are the names of m's parameters as they are typed: "NOISE
// REDUCTION" is noise-reduction, and "OCT -1" oct-minus-1. One that several
// parameters share gets their index: pan-17, pan-25. Those that can't be set
// or that the unit hides give way to one that is shown.
func paramNames(m quadcortex.ModelInfo) []string {
	names, shown := make([]string, len(m.Params)), map[string]int{}
	for i, p := range m.Params {
		names[i] = typed(p.Name)
		if _, err := strconv.Atoi(names[i]); err == nil || names[i] == "" {
			names[i] = strings.TrimSuffix("p-"+names[i], "-") // a number is an index
		}
		if offered(p) {
			shown[names[i]]++
		}
	}
	times := map[string]int{}
	for _, n := range names {
		times[n]++
	}
	for i, n := range names {
		if times[n] > 1 && !(offered(m.Params[i]) && shown[n] == 1) {
			names[i] = n + "-" + strconv.Itoa(i)
		}
	}
	return names
}

// offered reports whether p is a value the unit shows its user.
func offered(p quadcortex.ParamInfo) bool { return p.Settable() && !p.Hidden }

// typed is name in lower case, its words joined by dashes. A sign before a
// digit is spelled out, for it tells two names apart.
func typed(name string) string {
	var b strings.Builder
	runes := []rune(strings.ToLower(name))
	for i, r := range runes {
		next := i+1 < len(runes) && unicode.IsDigit(runes[i+1])
		first := i == 0 || unicode.IsSpace(runes[i-1])
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '-' && next && first:
			b.WriteString(" minus ")
		case r == '+' && next && first:
			b.WriteString(" plus ")
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), "-")
}

// decimals is how many decimals a value of p is shown with at most.
func decimals(p param) int {
	switch span := p.Max - p.Min; {
	case p.Integer && span >= 20: // the unit shows it without decimals
		return 0
	case span >= 1000:
		return 1
	case span >= 100:
		return 2
	}
	return 3
}

// shownValue is what p shows at the wire value v: a label, or the shortest
// decimal that stands for the same wire value, so that what was set is what is
// read. A value turned to on the unit may have no such decimal; it is rounded.
func shownValue(p param, v float64) (string, error) {
	switch {
	case p.Dynamic:
		return p.at(v)
	case len(p.Labels) > 0:
		if l, ok := p.LabelAt(v); ok {
			return l, nil
		}
		return "", fmt.Errorf("%s stands at none of its labels", p.Name)
	case !p.Scaled():
		return strconv.FormatFloat(v, 'f', -1, 32), nil
	}
	real, ok := p.Decode(v)
	if !ok {
		return "", fmt.Errorf("%s is at %v, outside its range", p.Name, v)
	}
	most := decimals(p)
	for q := range most + 1 {
		s := decimal(real, q)
		x, _ := strconv.ParseFloat(s, 64)
		if e, err := p.Encode(x); err == nil && near(e, v) {
			return s, nil
		}
	}
	return decimal(real, most), nil
}

// decimal is x with at most q decimals and no needless zeros.
func decimal(x float64, q int) string {
	s := strconv.FormatFloat(x, 'f', q, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

// near reports whether two wire values are the same float32, or neighbours.
func near(a, b float64) bool {
	x, y := float32(a), float32(b)
	return x == y || math.Nextafter32(x, y) == y
}

// wireValue is the wire value of p for the omen, which must be written as
// shownValue shows it: whoever set it compares the two.
func wireValue(p param, omen string) (float64, error) {
	if p.Dynamic {
		return p.choose(omen)
	}
	if len(p.Labels) > 0 {
		if !slices.Contains(p.Labels, omen) {
			return 0, usageError(fmt.Sprintf("%s is one of: %s", p.Name, strings.Join(p.Labels, ", ")))
		}
		return p.EncodeLabel(omen)
	}
	number := strings.TrimSpace(omen)
	if p.Scaled() {
		// What the unit shows at the ends, such as OFF.
		for label, end := range map[string]float64{p.MinLabel: p.Min, p.MaxLabel: p.Max} {
			if label != "" && strings.EqualFold(number, label) {
				return 0, usageError(fmt.Sprintf("write %s as %s", omen, decimal(end, decimals(p))))
			}
		}
	}
	if p.Unit != "" && len(number) > len(p.Unit) && strings.EqualFold(number[len(number)-len(p.Unit):], p.Unit) {
		number = strings.TrimSpace(number[:len(number)-len(p.Unit)])
	}
	x, err := strconv.ParseFloat(number, 64)
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, usageError(fmt.Sprintf("%s takes a number %s, not %q", p.Name, span(p), omen))
	}
	if !p.Scaled() {
		if x < 0 || x > 1 {
			return 0, usageError(fmt.Sprintf("%s takes a number %s, not %s", p.Name, span(p), omen))
		}
		x = float64(float32(x))
		if s := strconv.FormatFloat(x, 'f', -1, 32); s != omen {
			return 0, usageError(fmt.Sprintf("write %s as %s", omen, s))
		}
		return x, nil
	}
	switch omen { // an end may have more decimals than are shown
	case decimal(p.Min, decimals(p)):
		x = p.Min
	case decimal(p.Max, decimals(p)):
		x = p.Max
	}
	if p.Type == "switch" && p.Steps == 2 && x != p.Min && x != p.Max {
		return 0, usageError(fmt.Sprintf("%s is either %s or %s", p.Name, decimal(p.Min, 3), decimal(p.Max, 3)))
	}
	if x < p.Min || x > p.Max {
		return 0, usageError(fmt.Sprintf("%s goes %s, and %s lies outside", p.Name, span(p), omen))
	}
	v, err := p.Encode(x)
	if err != nil {
		return 0, err
	}
	v = float64(float32(v))
	s, err := shownValue(p, v)
	if err != nil {
		return 0, err
	}
	if s != omen {
		exact := "a whole number"
		if most := decimals(p); most > 0 {
			exact = fmt.Sprintf("a plain number with at most %d decimals", most)
		}
		return 0, usageError(fmt.Sprintf("write %s as %s: %s", omen, s, exact))
	}
	return v, nil
}

// span tells the range of p in words: "from -90 to 0 dB".
func span(p param) string {
	if p.Dynamic {
		return "a source in this preset"
	}
	if !p.Scaled() {
		return "from 0 to 1 (the unit doesn't tell its real scale)"
	}
	return strings.TrimSpace(fmt.Sprintf("from %s to %s %s", decimal(p.Min, 3), decimal(p.Max, 3), p.Unit))
}

// paramCompleter offers the parameters of the block at the cell given before,
// with their ranges. Like every completer, it never waits for the unit.
func paramCompleter(r *rig, cfg *config) nwcli.Completer {
	return func(nc nwcli.Context) ([]nwcli.Candidate, nwcli.Directive) {
		m, ok := modelAt(r, cfg, nc.Operands)
		if !ok {
			return nil, nwcli.NoFiles
		}
		var out []nwcli.Candidate
		for i, name := range paramNames(m) {
			p := param{ParamInfo: m.Params[i]}
			if !offered(p.ParamInfo) {
				continue
			}
			told := span(p)
			if len(p.Labels) > 0 {
				told = strings.Join(p.Labels, ", ")
			}
			out = append(out, nwcli.Candidate{Value: name, Description: told})
		}
		return out, nwcli.NoFiles | nwcli.KeepOrder
	}
}

// valueCompleter offers what the parameter given before may show: its labels,
// or the ends of its range and its default.
func valueCompleter(r *rig, cfg *config) nwcli.Completer {
	return func(nc nwcli.Context) ([]nwcli.Candidate, nwcli.Directive) {
		d := r.current()
		if d == nil || len(nc.Operands) < 2 {
			return nil, nwcli.NoFiles
		}
		c, err := cfg.cell(nc.Operands[0])
		if err != nil {
			return nil, nwcli.NoFiles
		}
		_, p, err := parameter(offline(), d, c, nc.Operands[1])
		if err != nil {
			return nil, nwcli.NoFiles
		}
		var out []nwcli.Candidate
		add := func(value, told string) {
			if !slices.ContainsFunc(out, func(c nwcli.Candidate) bool { return c.Value == value }) {
				out = append(out, nwcli.Candidate{Value: value, Description: told})
			}
		}
		end := func(told, label string) string {
			if label != "" {
				return told + ", shown as " + label
			}
			return told
		}
		switch {
		case p.Dynamic:
			for _, s := range p.sources {
				if s.IsBlock {
					add(sourceName(s), s.Name)
				} else {
					add(s.Name, "")
				}
			}
		case len(p.Labels) > 0:
			for _, l := range p.Labels {
				add(l, "")
			}
		case p.Scaled():
			add(decimal(p.Min, decimals(p)), end(strings.TrimSpace("lowest "+p.Unit), p.MinLabel))
			if p.HasDefault && p.Default > p.Min && p.Default < p.Max {
				add(decimal(p.Default, decimals(p)), "default")
			}
			add(decimal(p.Max, decimals(p)), end(strings.TrimSpace("highest "+p.Unit), p.MaxLabel))
		}
		return out, nwcli.NoFiles | nwcli.KeepOrder
	}
}

// offline is a context for what must be answered from memory: what would ask
// the unit fails at once.
func offline() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// modelAt is the model of the block at the cell operands begin with.
func modelAt(r *rig, cfg *config, operands []string) (quadcortex.ModelInfo, bool) {
	d := r.current()
	if d == nil || len(operands) == 0 {
		return quadcortex.ModelInfo{}, false
	}
	c, err := cfg.cell(operands[0])
	if err != nil {
		return quadcortex.ModelInfo{}, false
	}
	b, ok := d.Block(c)
	if !ok {
		return quadcortex.ModelInfo{}, false
	}
	return modelOf(d, b)
}

func modelOf(d device, b block) (quadcortex.ModelInfo, bool) {
	cat, err := d.Catalogue(offline())
	if err != nil {
		return quadcortex.ModelInfo{}, false
	}
	return cat.Model(b.Model)
}

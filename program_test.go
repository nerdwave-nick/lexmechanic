package lexmechanic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nerdwave-nick/nwcli"
)

// unit is a fake device behind the test lexmechanic.
type unit struct {
	mu     sync.Mutex
	scene  string
	mutes  map[string]string
	params map[string]string
	calls  atomic.Int32
	fail   error
}

func newUnit() *unit {
	return &unit{scene: "A", mutes: map[string]string{"1A": "off", "2B": "off"}, params: map[string]string{}}
}

func testProgram(u *unit) *Program {
	return &Program{
		Name: "rig", Title: "Test rig", Version: "1.2.3", Summary: "Control the test rig",
		Spirits: []*Spirit{
			{
				Name: "scene", Summary: "The active scene", Omen: Choice("A", "B", "C"), OmenName: "SCENE",
				Scan: func(context.Context, []string) (string, error) {
					u.mu.Lock()
					defer u.mu.Unlock()
					return u.scene, nil
				},
				Enact: func(_ context.Context, _ []string, omen string) error {
					u.calls.Add(1)
					if u.fail != nil {
						return u.fail
					}
					u.mu.Lock()
					defer u.mu.Unlock()
					u.scene = omen
					return nil
				},
			},
			{
				Name: "mute", Summary: "A row's mute", Facets: []Facet{{Name: "ROW", Value: Choice("1A", "2B")}},
				Omen: Choice("on", "off"), OmenName: "STATE",
				Scan: func(_ context.Context, f []string) (string, error) {
					u.mu.Lock()
					defer u.mu.Unlock()
					return u.mutes[f[0]], nil
				},
				Enact: func(_ context.Context, f []string, omen string) error {
					u.mu.Lock()
					defer u.mu.Unlock()
					u.mutes[f[0]] = omen
					return nil
				},
			},
			{
				Name: "param", Summary: "A block parameter",
				Facets: []Facet{{Name: "CELL", Value: Dynamic("cells")}, {Name: "INDEX", Value: Number(nwcli.Between(0, 9).Every(1))}},
				Omen:   Number(nwcli.Between(0, 1)), OmenName: "VALUE",
				Scan: func(_ context.Context, f []string) (string, error) {
					u.mu.Lock()
					defer u.mu.Unlock()
					return u.params[strings.Join(f, " ")], nil
				},
				Enact: func(_ context.Context, f []string, omen string) error {
					u.mu.Lock()
					defer u.mu.Unlock()
					u.params[strings.Join(f, " ")] = omen
					return nil
				},
			},
			{
				Name: "dirty", Summary: "Unsaved changes", Omen: Choice("yes", "no"),
				Scan: func(context.Context, []string) (string, error) { return "no", nil },
			},
			{
				Name: "preset", Summary: "The loaded preset",
				Incantations: []*Incantation{{Name: "next", Summary: "Recall the next preset", Run: func(context.Context, []string) error {
					u.calls.Add(1)
					return nil
				}}},
			},
		},
		Completers: map[string]nwcli.Completer{
			"cells": func(nwcli.Context) ([]nwcli.Candidate, nwcli.Directive) {
				return []nwcli.Candidate{{Value: "2B/8", Description: "a block"}}, nwcli.NoFiles
			},
		},
	}
}

func invoke(p *Program, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = p.run(context.Background(), args, &out, &errOut, true)
	return code, out.String(), errOut.String()
}

func TestScanAndEnact(t *testing.T) {
	u := newUnit()
	p := testProgram(u)
	if code, out, _ := invoke(p, "scene", "scan"); code != ExitOK || out != "A\n" {
		t.Fatalf("scene scan = %d %q", code, out)
	}
	if code, _, errOut := invoke(p, "scene", "enact", "B"); code != ExitOK || errOut != "" {
		t.Fatalf("scene enact = %d %q", code, errOut)
	}
	if code, out, _ := invoke(p, "scene", "scan"); code != ExitOK || out != "B\n" {
		t.Fatalf("after enact: %d %q", code, out)
	}
	if code, _, _ := invoke(p, "mute", "enact", "2B", "on"); code != ExitOK || u.mutes["2B"] != "on" {
		t.Fatalf("mute enact = %d, mutes %v", code, u.mutes)
	}
	if code, out, _ := invoke(p, "mute", "scan", "2B"); out != "on\n" || code != ExitOK {
		t.Fatalf("mute scan = %d %q", code, out)
	}
	if code, _, _ := invoke(p, "param", "enact", "2B/8", "3", "0.75"); code != ExitOK || u.params["2B/8 3"] != "0.75" {
		t.Fatalf("param enact = %d, params %v", code, u.params)
	}
	if code, out, _ := invoke(p, "dirty", "scan"); code != ExitOK || out != "no\n" {
		t.Fatalf("dirty scan = %d %q", code, out)
	}
	if code, _, _ := invoke(p, "preset", "next"); code != ExitOK || u.calls.Load() != 2 {
		t.Fatalf("preset next = %d, calls %d", code, u.calls.Load())
	}
}

func TestValuesAreCheckedBeforeHandlers(t *testing.T) {
	u := newUnit()
	p := testProgram(u)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"scene", "enact", "Z"}, `SCENE "Z" is not one of A, B, C`},
		{[]string{"mute", "scan", "3C"}, `ROW "3C" is not one of 1A, 2B`},
		{[]string{"mute", "enact", "2B"}, "want 1 facet(s) and an omen"},
		{[]string{"param", "enact", "2B/8", "3", "1.5"}, "VALUE 1.5 is out of range 0..1"},
		{[]string{"param", "enact", "2B/8", "2.5", "0.5"}, "INDEX 2.5 is not a step of 1 from 0"},
		{[]string{"param", "enact", "2B/8", "x", "0.5"}, `INDEX "x" is not a number`},
		{[]string{"param", "scan", "2B/8"}, "want 2 facet(s), got 1"},
	} {
		code, _, errOut := invoke(p, tc.args...)
		if code != ExitUsage || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q, want usage error %q", tc.args, code, errOut, tc.want)
		}
	}
	if u.calls.Load() != 0 {
		t.Fatal("a handler ran for an invalid value")
	}
	// Steps are compared with a tolerance, so decimal steps work.
	p2 := &Program{Name: "x", Spirits: []*Spirit{{Name: "level", Omen: Number(nwcli.Between(0.1, 0.9).Every(0.2)),
		Enact: func(context.Context, []string, string) error { return nil }}}}
	if code, _, errOut := invoke(p2, "level", "enact", "0.7"); code != ExitOK {
		t.Fatalf("0.7 on a 0.2 grid from 0.1: %d %q", code, errOut)
	}
}

func TestExitStatuses(t *testing.T) {
	u := newUnit()
	p := testProgram(u)
	u.fail = errors.New("device busy")
	if code, _, errOut := invoke(p, "scene", "enact", "B"); code != ExitFailed || !strings.Contains(errOut, "device busy") {
		t.Fatalf("failure = %d %q", code, errOut)
	}
	u.fail = fmt.Errorf("no echo: %w", ErrUnconfirmed)
	if code, _, _ := invoke(p, "scene", "enact", "B"); code != ExitUnconfirmed {
		t.Fatalf("unconfirmed = %d", code)
	}
	if code, _, errOut := invoke(p, "ghost"); code != ExitUsage || !strings.Contains(errOut, "--help") {
		t.Fatalf("unknown command = %d %q", code, errOut)
	}
	if code, out, _ := invoke(p, "mute"); code != ExitOK || !strings.Contains(out, "scan") || !strings.Contains(out, "enact") {
		t.Fatalf("bare machine-spirit shows its help: %d %q", code, out)
	}
	if code, out, _ := invoke(p, "--help"); code != ExitOK || !strings.Contains(out, "Control the test rig") {
		t.Fatalf("help = %d %q", code, out)
	}
}

func TestReservedNamesRefuseToStart(t *testing.T) {
	for name, p := range map[string]*Program{
		"lex spirit":              {Name: "x", Spirits: []*Spirit{{Name: "lex"}}},
		"scan incantation":        {Name: "x", Spirits: []*Spirit{{Name: "a", Incantations: []*Incantation{{Name: "scan", Run: func(context.Context, []string) error { return nil }}}}}},
		"__ spirit":               {Name: "x", Spirits: []*Spirit{{Name: "__a"}}},
		"no name":                 {Spirits: []*Spirit{{Name: "a"}}},
		"incantation without Run": {Name: "x", Spirits: []*Spirit{{Name: "a", Incantations: []*Incantation{{Name: "go"}}}}},
		"duplicate spirit":        {Name: "x", Spirits: []*Spirit{{Name: "a"}, {Name: "a"}}},
	} {
		code, _, errOut := invoke(p, "--help")
		if code != ExitFailed || !strings.Contains(errOut, "refusing to start") {
			t.Errorf("%s: %d %q", name, code, errOut)
		}
	}
}

func TestExpoundPrintsACheckedLexicon(t *testing.T) {
	p := testProgram(newUnit())
	code, out, errOut := invoke(p, "lex", "expound")
	if code != ExitOK {
		t.Fatalf("expound = %d %q", code, errOut)
	}
	var l Lexicon
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatal(err)
	}
	if err := l.Check(); err != nil {
		t.Fatal(err)
	}
	if l.Name != "rig" || l.Version != "1.2.3" || len(l.MachineSpirits) != 5 {
		t.Fatalf("lexicon = %+v", l)
	}
	dirty := l.MachineSpirits[3]
	if dirty.Enact != nil || dirty.Omens == nil || dirty.Omens.Kind != "choice" {
		t.Fatalf("read-only spirit = %+v", dirty)
	}
	preset := l.MachineSpirits[4]
	if preset.Scan != nil || len(preset.Incantations) != 1 {
		t.Fatalf("incantation-only spirit = %+v", preset)
	}
	if facets := l.Facets(l.MachineSpirits[2]); len(facets) != 2 || facets[1].Value.Range == nil {
		t.Fatalf("param facets = %+v", facets)
	}
}

func TestCompletion(t *testing.T) {
	p := testProgram(newUnit())
	if code, out, _ := invoke(p, "__complete", "mute", "enact", "2B", ""); code != ExitOK || !strings.HasPrefix(out, "on\noff\n:") {
		t.Fatalf("omen completion = %d %q", code, out)
	}
	if _, out, _ := invoke(p, "__complete", "param", "scan", ""); !strings.HasPrefix(out, "2B/8\ta block\n") {
		t.Fatalf("dynamic facet completion = %q", out)
	}
	if code, out, _ := invoke(p, "lex", "completion", "bash"); code != ExitOK || !strings.Contains(out, "__complete") {
		t.Fatalf("completion script = %d %q", code, out)
	}
}

func fakeExecutable(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	real := filepath.Join(dir, "rig-1.2.3")
	if err := os.WriteFile(real, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "rig")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	old := executable
	executable = func() (string, error) { return link, nil }
	t.Cleanup(func() { executable = old })
	return real
}

func TestEnlistAndDelist(t *testing.T) {
	real := fakeExecutable(t)
	state := t.TempDir()
	p := testProgram(newUnit())
	code, out, errOut := invoke(p, "lex", "enlist", "--state", state)
	path := filepath.Join(state, "lexmechanics", "rig.json")
	if code != ExitOK || strings.TrimSpace(out) != path {
		t.Fatalf("enlist = %d %q %q", code, out, errOut)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var e Enlistment
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	if err := e.Check(path); err != nil {
		t.Fatal(err)
	}
	// sha256("binary"), the resolved path, and a recent time.
	if e.Binary.Path != real || e.Binary.Size != 6 || e.Binary.SHA256 != "9a3a45d01531a20e89ac6ae10b0b0beb0492acd7216a368aa062d1a5fecaf9cd" {
		t.Fatalf("binary = %+v", e.Binary)
	}
	if time.Since(e.Enlisted) > time.Minute || e.Enlisted.Location() != time.UTC {
		t.Fatalf("enlisted = %v", e.Enlisted)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
	if code, _, _ := invoke(p, "lex", "delist", "--state", state); code != ExitOK {
		t.Fatal("delist failed")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("delist left the enlistment")
	}
	if code, _, _ := invoke(p, "lex", "delist", "--state", state); code != ExitOK {
		t.Fatal("delisting twice must succeed")
	}
}

func TestStateDirPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SERVITOR_STATE", "")
	t.Setenv("XDG_STATE_HOME", "")
	check := func(want string) {
		t.Helper()
		if got, err := StateDir(""); err != nil || got != want {
			t.Fatalf("StateDir = %q, %v; want %q", got, err, want)
		}
	}
	check(filepath.Join(home, ".local", "state", "servitor"))
	t.Setenv("XDG_STATE_HOME", "relative/ignored")
	check(filepath.Join(home, ".local", "state", "servitor"))
	t.Setenv("XDG_STATE_HOME", "/xdg")
	check("/xdg/servitor")
	t.Setenv("SERVITOR_STATE", "/servitor-state")
	check("/servitor-state")
	if got, _ := StateDir("/explicit"); got != "/explicit" {
		t.Fatalf("explicit dir = %q", got)
	}
}

func startDaemon(t *testing.T, p *Program) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Serve(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(p.Daemon.Socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("serve: %v", err)
			}
		})
	}
}

func TestDaemonForwards(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "rig.sock")
	daemonUnit, clientUnit := newUnit(), newUnit()
	var ran atomic.Bool
	daemon := testProgram(daemonUnit)
	daemon.Daemon = &Daemon{Socket: socket, Run: func(ctx context.Context) error {
		ran.Store(true)
		<-ctx.Done()
		return ctx.Err()
	}}
	client := testProgram(clientUnit)
	client.Daemon = &Daemon{Socket: socket}

	// Without a daemon, commands fail with a hint, but help and lex work.
	if code, _, errOut := invoke(client, "scene", "scan"); code != ExitFailed || !strings.Contains(errOut, "lex serve") {
		t.Fatalf("no daemon = %d %q", code, errOut)
	}
	if code, _, _ := invoke(client, "lex", "expound"); code != ExitOK {
		t.Fatal("lex expound must not need the daemon")
	}

	stop := startDaemon(t, daemon)
	defer stop()
	if code, _, _ := invoke(client, "scene", "enact", "C"); code != ExitOK {
		t.Fatal("forwarded enact failed")
	}
	if daemonUnit.scene != "C" || clientUnit.scene != "A" {
		t.Fatalf("the daemon must run the handler: daemon %q client %q", daemonUnit.scene, clientUnit.scene)
	}
	if code, out, _ := invoke(client, "scene", "scan"); code != ExitOK || out != "C\n" {
		t.Fatalf("forwarded scan = %d %q", code, out)
	}
	if code, _, errOut := invoke(client, "scene", "enact", "Z"); code != ExitUsage || !strings.Contains(errOut, "not one of") {
		t.Fatalf("forwarded usage error = %d %q", code, errOut)
	}
	if _, out, _ := invoke(client, "__complete", "param", "scan", ""); !strings.HasPrefix(out, "2B/8") {
		t.Fatalf("forwarded completion = %q", out)
	}
	if !ran.Load() {
		t.Fatal("Daemon.Run did not run")
	}
	// A second daemon on a live socket refuses.
	if err := daemon.Serve(context.Background()); err == nil || !strings.Contains(err.Error(), "already answers") {
		t.Fatalf("second daemon: %v", err)
	}
	stop()
	if _, err := os.Stat(socket); !os.IsNotExist(err) {
		t.Fatal("the daemon left its socket behind")
	}
}

func TestDaemonDirectAndStaleSocket(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "rig.sock")
	if err := os.WriteFile(socket, nil, 0o600); err != nil { // stale leftover
		t.Fatal(err)
	}
	u := newUnit()
	direct := testProgram(u)
	direct.Daemon = &Daemon{Socket: socket, Direct: true}
	if code, _, _ := invoke(direct, "scene", "enact", "B"); code != ExitOK || u.scene != "B" {
		t.Fatalf("direct fallback = %d, scene %q", code, u.scene)
	}
	d := testProgram(newUnit())
	d.Daemon = &Daemon{Socket: socket}
	stop := startDaemon(t, d)
	stop()
}

func TestDaemonRunErrorStopsServing(t *testing.T) {
	p := testProgram(newUnit())
	p.Daemon = &Daemon{Socket: filepath.Join(t.TempDir(), "rig.sock"), Run: func(context.Context) error {
		return errors.New("device gone for good")
	}}
	if err := p.Serve(context.Background()); err == nil || !strings.Contains(err.Error(), "device gone") {
		t.Fatalf("serve = %v", err)
	}
}

package lexmechanic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// askingProgram has an enact and an incantation that ask for consent.
func askingProgram(changed *int) *Program {
	act := func(ctx context.Context) error {
		if !Consented(ctx) {
			return fmt.Errorf("wrapped: %w", NeedsConsent("Discards\n  your edits."))
		}
		if Foreseeing(ctx) {
			return Foreseen("Would change it.")
		}
		*changed++
		return nil
	}
	p := testProgram(newUnit())
	p.Spirits[0].Enact = func(ctx context.Context, _ []string, _ string) error { return act(ctx) }
	p.Spirits[0].Foresees = true
	p.Spirits[4].Incantations[0].Run = func(ctx context.Context, _ []string) error { return act(ctx) }
	p.Spirits[4].Incantations[0].Foresees = true
	return p
}

func TestConsent(t *testing.T) {
	var changed int
	p := askingProgram(&changed)
	socket := privateSocket(t)
	served := askingProgram(&changed)
	served.Daemon = &Daemon{Socket: socket}
	defer startDaemon(t, served)()
	forwarding := askingProgram(&changed)
	forwarding.Daemon = &Daemon{Socket: socket}

	for name, p := range map[string]*Program{"direct": p, "forwarded": forwarding} {
		for _, command := range [][]string{{"scene", "enact", "B"}, {"preset", "next"}} {
			changed = 0
			speak := func(flags ...string) (int, string, string) {
				return invoke(p, append(append([]string{}, command...), flags...)...)
			}
			if code, out, errOut := speak(); code != ExitNeedsConsent || out != "Discards your edits.\n" || !strings.Contains(errOut, "--consent") {
				t.Errorf("%s %v = %d %q %q", name, command, code, out, errOut)
			}
			if code, out, errOut := speak("--foresee"); code != ExitNeedsConsent || out != "Discards your edits.\n" || !strings.Contains(errOut, "only foreseen") {
				t.Errorf("%s %v --foresee = %d %q %q", name, command, code, out, errOut)
			}
			if code, out, errOut := speak("--foresee", "--consent"); code != ExitOK || out != "Would change it.\n" || !strings.Contains(errOut, "only foreseen") {
				t.Errorf("%s %v --foresee --consent = %d %q %q", name, command, code, out, errOut)
			}
			if changed != 0 {
				t.Errorf("%s %v changed something without consent", name, command)
			}
			if code, out, errOut := speak("--consent"); code != ExitOK || out+errOut != "" || changed != 1 {
				t.Errorf("%s %v --consent = %d %q %q, changed %d", name, command, code, out, errOut, changed)
			}
		}
	}
}

func TestConsentMisuse(t *testing.T) {
	p := testProgram(newUnit())
	enact := func(err error) { p.Spirits[0].Enact = func(context.Context, []string, string) error { return err } }

	// Asking again despite consent would make callers loop.
	enact(NeedsConsent("Really?"))
	if code, out, _ := invoke(p, "scene", "enact", "B", "--consent"); code != ExitFailed || out != "" {
		t.Errorf("asking despite consent = %d %q, want 1", code, out)
	}
	// A question promises that nothing changed; an unconfirmed outcome can't.
	enact(fmt.Errorf("%w: %w", ErrUnconfirmed, NeedsConsent("Really?")))
	if code, out, _ := invoke(p, "scene", "enact", "B"); code != ExitUnconfirmed || out != "" {
		t.Errorf("unconfirmed question = %d %q, want 3", code, out)
	}
	// Neither a question nor a foresight may hide a failure.
	enact(errors.Join(NeedsConsent("Really?"), errors.New("unit gone")))
	if code, out, _ := invoke(p, "scene", "enact", "B"); code != ExitFailed || out != "" {
		t.Errorf("question joined with a failure = %d %q, want 1", code, out)
	}
	p2 := testProgram(newUnit())
	p2.Spirits[0].Foresees = true
	p2.Spirits[0].Enact = func(context.Context, []string, string) error {
		return errors.Join(Foreseen("Would do it."), errors.New("unit gone"))
	}
	if code, out, _ := invoke(p2, "scene", "enact", "B", "--foresee"); code != ExitFailed || out != "" {
		t.Errorf("foresight joined with a failure = %d %q, want 1", code, out)
	}
	enact(NeedsConsent(""))
	if code, out, _ := invoke(p, "scene", "enact", "B"); code != ExitNeedsConsent || strings.TrimSpace(out) == "" {
		t.Errorf("an empty question = %d %q, want 4 and some text", code, out)
	}
	enact(Foreseen("nothing done"))
	if code, _, _ := invoke(p, "scene", "enact", "B"); code != ExitFailed {
		t.Errorf("foreseeing unasked = %d, want 1", code)
	}
	// Without Foresees the handler would act, so the flag isn't there.
	enact(nil)
	if code, _, _ := invoke(p, "scene", "enact", "B", "--foresee"); code != ExitUsage {
		t.Errorf("--foresee without Foresees = %d, want 2", code)
	}
	q := testProgram(newUnit())
	q.Spirits[3].Foresees = true // has no Enact
	if _, err := q.Command(); err == nil {
		t.Error("Foresees without Enact must be refused")
	}
}

func TestDaemonOfAnotherBuildRunsNothing(t *testing.T) {
	socket := privateSocket(t)
	u := newUnit()
	p := testProgram(u)
	p.Daemon = &Daemon{Socket: socket, identity: "old"}
	defer startDaemon(t, p)()

	local := newUnit()
	client := testProgram(local)
	client.Daemon = &Daemon{Socket: socket, Direct: true, identity: "new"}
	for _, args := range [][]string{{"scene", "enact", "B"}, {"scene", "scan"}} {
		if code, out, errOut := invoke(client, args...); code != ExitFailed || out != "" || !strings.Contains(errOut, "different build") {
			t.Errorf("%v = %d %q %q", args, code, out, errOut)
		}
	}
	if u.calls.Load() != 0 || local.calls.Load() != 0 {
		t.Error("a command of another build was performed")
	}
	if code, out, errOut := invoke(client, "__complete", "scene", "enact", ""); code != ExitOK || !strings.HasPrefix(out, "A\n") || errOut != "" {
		t.Errorf("completion = %d %q %q", code, out, errOut)
	}
}

// Programs from before the build check must neither be obeyed nor obey.
func TestBuildCheckWithOlderPrograms(t *testing.T) {
	// An older command sends "args" and knows only stdout, stderr and code.
	socket := privateSocket(t)
	u := newUnit()
	p := testProgram(u)
	p.Daemon = &Daemon{Socket: socket}
	defer startDaemon(t, p)()
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintln(conn, `{"args":["scene","enact","B"]}`)
	var answer struct {
		Stderr string
		Code   int
	}
	if err := json.NewDecoder(conn).Decode(&answer); err != nil {
		t.Fatal(err)
	}
	if answer.Code != ExitFailed || !strings.Contains(answer.Stderr, "different build") || u.calls.Load() != 0 {
		t.Errorf("older command: %+v, %d calls", answer, u.calls.Load())
	}

	// An older daemon reads "args" and answers without a build.
	oldSocket := privateSocket(t)
	l, err := net.Listen("unix", oldSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	performed := make(chan []string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var req struct{ Args []string }
		json.NewDecoder(c).Decode(&req)
		performed <- req.Args
		fmt.Fprintln(c, `{"stdout":"usage","stderr":"","code":0}`)
	}()
	client := testProgram(newUnit())
	client.Daemon = &Daemon{Socket: oldSocket}
	if code, out, errOut := invoke(client, "scene", "enact", "B"); code != ExitFailed || out != "" || !strings.Contains(errOut, "different build") {
		t.Errorf("older daemon = %d %q %q", code, out, errOut)
	}
	if args := <-performed; len(args) != 0 {
		t.Errorf("an older daemon was told to perform %v", args)
	}
}

// Foreseeing changes nothing, so its failures are never "unconfirmed".
func TestForeseeingNeverExitsUnconfirmed(t *testing.T) {
	boom := func(context.Context, []string, string) error { panic("bug") }
	p := testProgram(newUnit())
	p.Spirits[0].Enact, p.Spirits[0].Foresees = boom, true
	if code, _, errOut := invoke(p, "scene", "enact", "B", "--foresee"); code != ExitFailed || !strings.Contains(errOut, "internal error") {
		t.Errorf("panic while foreseeing = %d %q, want 1", code, errOut)
	}
	// Without a daemon as well, a panicking change is unconfirmed.
	if code, _, _ := invoke(p, "scene", "enact", "B"); code != ExitUnconfirmed {
		t.Errorf("panic while enacting = %d, want 3", code)
	}

	socket := privateSocket(t)
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close() // lost midway
		}
	}()
	p.Daemon = &Daemon{Socket: socket}
	if code, _, _ := invoke(p, "scene", "enact", "B", "--foresee"); code != ExitFailed {
		t.Errorf("daemon lost while foreseeing = %d, want 1", code)
	}
	if code, _, _ := invoke(p, "scene", "enact", "B"); code != ExitUnconfirmed {
		t.Errorf("daemon lost while enacting = %d, want 3", code)
	}
}

// The build ID must change with the program and survive a copy.
func TestBuildIDFollowsTheContents(t *testing.T) {
	dir := t.TempDir()
	build := func(name, src string, flags ...string) string {
		t.Helper()
		file, bin := filepath.Join(dir, "main.go"), filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", append(append([]string{"build", "-o", bin}, flags...), file)...)
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}
		return goBuildID(bytes.NewReader(data))
	}
	const a, b = `package main; var v = "x"; func main() { println(v) }`, `package main; var v = "y"; func main() { println(v) }`
	first := build("a", a)
	if first == "" || first != build("a2", a) {
		t.Errorf("rebuilding changed the ID %q, or there is none", first)
	}
	if first == build("b", b) || first == build("v", a, "-ldflags=-X main.v=z") {
		t.Error("another program has the same ID")
	}
	if id := build("none", a, "-ldflags=-buildid="); id != "" {
		t.Errorf("ID of a binary without one = %q", id)
	}
	if id, err := buildIdentity(); err != nil || id == "" {
		t.Errorf("this binary: %q, %v", id, err)
	}
}

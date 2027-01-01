package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/lexmechanic"
)

// fakeDevice is a Quad Cortex session in memory.
type fakeDevice struct {
	mu     sync.Mutex
	scene  quadcortex.Scene
	preset quadcortex.PresetRef
	dirty  bool
	writes int
	// recalling holds a recall until it is closed; brings is what the preset
	// recalled brings along.
	recalling chan struct{}
	brings    func()
	// dirtyAfter delays the unsaved-changes flag after a write, as the unit does.
	dirtyAfter time.Duration
	muted      map[quadcortex.Row]bool
	gate       map[quadcortex.Row]bool
	blocks     map[quadcortex.Cell]block
	fail       error // returned by the next write
	// afterWrite happens on the unit a moment after the next write.
	afterWrite func()
	// noCatalogue is why the catalogue of blocks cannot be read.
	noCatalogue error
	done        chan struct{}
	err         error
	closed      atomic.Bool
}

func newFakeDevice() *fakeDevice {
	cell := quadcortex.Cell{Row: quadcortex.Row2B, Column: 7}
	return &fakeDevice{
		scene:  quadcortex.SceneH,
		preset: quadcortex.PresetRef{Setlist: "/media/p4/Presets/Demo", Position: 2},
		muted:  map[quadcortex.Row]bool{},
		gate:   map[quadcortex.Row]bool{quadcortex.Row2A: true},
		blocks: map[quadcortex.Cell]block{cell: {Cell: cell, Model: 16005, Params: map[int]float64{1: 0.5}}},
		done:   make(chan struct{}),
	}
}

func (f *fakeDevice) lock() func()                      { f.mu.Lock(); return f.mu.Unlock }
func (f *fakeDevice) Scene() quadcortex.Scene           { defer f.lock()(); return f.scene }
func (f *fakeDevice) Preset() quadcortex.PresetRef      { defer f.lock()(); return f.preset }
func (f *fakeDevice) PresetName() string                { return "Lead" }
func (f *fakeDevice) Dirty() bool                       { defer f.lock()(); return f.dirty }
func (f *fakeDevice) OutputMuted(r quadcortex.Row) bool { defer f.lock()(); return f.muted[r] }
func (f *fakeDevice) NoiseGate(r quadcortex.Row) bool   { defer f.lock()(); return f.gate[r] }
func (f *fakeDevice) Block(c quadcortex.Cell) (block, bool) {
	defer f.lock()()
	b, ok := f.blocks[c]
	return b, ok
}

func (f *fakeDevice) Blocks() []block {
	defer f.lock()()
	var out []block
	for _, b := range f.blocks {
		out = append(out, b)
	}
	return out
}

// write applies fn unless a failure is queued.
func (f *fakeDevice) write(fn func()) error {
	defer f.lock()()
	if err := f.fail; err != nil {
		f.fail = nil
		return err
	}
	f.writes++
	fn()
	if after := f.afterWrite; after != nil { // once, a moment later
		f.afterWrite = nil
		time.AfterFunc(20*time.Millisecond, func() { defer f.lock()(); after() })
	}
	if f.dirtyAfter > 0 {
		time.AfterFunc(f.dirtyAfter, func() { defer f.lock()(); f.dirty = true })
		return nil
	}
	f.dirty = true
	return nil
}

func (f *fakeDevice) SetScene(_ context.Context, s quadcortex.Scene) error {
	return f.write(func() { f.scene = s })
}

func (f *fakeDevice) RecallPreset(_ context.Context, p quadcortex.PresetRef) error {
	if f.recalling != nil {
		<-f.recalling
	}
	err := f.write(func() {
		f.preset = p
		if f.brings != nil {
			f.brings()
		}
	})
	if err == nil { // the loaded preset replaces any unsaved changes
		defer f.lock()()
		f.dirty = false
	}
	return err
}

func (f *fakeDevice) SetOutputMuted(_ context.Context, r quadcortex.Row, m bool) error {
	return f.write(func() { f.muted[r] = m })
}

func (f *fakeDevice) SetNoiseGate(_ context.Context, r quadcortex.Row, on bool) error {
	return f.write(func() { f.gate[r] = on })
}

func (f *fakeDevice) SetBypass(_ context.Context, c quadcortex.Cell, b bool) error {
	return f.write(func() {
		blk := f.blocks[c]
		blk.Bypassed = b
		f.blocks[c] = blk
	})
}

func (f *fakeDevice) SetParameter(_ context.Context, c quadcortex.Cell, i int, v float64) error {
	// Like the unit, keep the value as a float32.
	return f.write(func() { f.blocks[c].Params[i] = float64(float32(v)) })
}

func (f *fakeDevice) Done() <-chan struct{} { return f.done }
func (f *fakeDevice) Err() error            { defer f.lock()(); return f.err }
func (f *fakeDevice) Close() error {
	if f.closed.CompareAndSwap(false, true) {
		f.unplug(quadcortex.ErrClosed)
	}
	return nil
}

// unplug ends the session as if the unit went away.
func (f *fakeDevice) unplug(err error) {
	f.mu.Lock()
	if f.err == nil {
		f.err = err
		close(f.done)
	}
	f.mu.Unlock()
}

// connector hands out fake devices and counts the attempts.
type connector struct {
	mu       sync.Mutex
	devices  []*fakeDevice
	attempts atomic.Int32
	fail     atomic.Bool
}

func (c *connector) connect(context.Context) (device, error) {
	c.attempts.Add(1)
	if c.fail.Load() {
		return nil, errors.New("no Quad Cortex found")
	}
	d := newFakeDevice()
	c.mu.Lock()
	c.devices = append(c.devices, d)
	c.mu.Unlock()
	return d, nil
}

func (c *connector) last() *fakeDevice {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.devices) == 0 {
		return nil
	}
	return c.devices[len(c.devices)-1]
}

func quiet(string, ...any) {}

func testRig(c *connector) *rig {
	r := newRig(c.connect, quiet)
	r.connectWait, r.minBackoff, r.maxBackoff, r.minSession = 500*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond, 0
	r.settle, r.relist = 20*time.Millisecond, 60*time.Millisecond
	return r
}

func testConfig(t *testing.T) *config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"rows": {"mic": "2B"}, "cells": {"tuner": "2B/8"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func invoke(t *testing.T, r *rig, cfg *config, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	p := program(r, cfg)
	p.Daemon = nil // run the handlers in-process
	code := p.Run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestMachineSpirits(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	steps := []struct {
		args []string
		out  string
	}{
		{[]string{"scene", "scan"}, "H\n"},
		{[]string{"scene", "enact", "B"}, ""},
		{[]string{"scene", "scan"}, "B\n"},
		{[]string{"preset", "scan"}, "2\n"},
		{[]string{"preset", "next", "--consent"}, ""}, // the scene change made it dirty
		{[]string{"preset", "scan"}, "3\n"},
		{[]string{"preset", "previous"}, ""},
		{[]string{"preset", "enact", "0"}, ""},
		{[]string{"preset", "scan"}, "0\n"},
		{[]string{"mute", "scan", "mic"}, "off\n"},
		{[]string{"mute", "enact", "mic", "on"}, ""},
		{[]string{"mute", "scan", "2B"}, "on\n"},
		{[]string{"gate", "scan", "2A"}, "on\n"},
		{[]string{"gate", "enact", "2A", "off"}, ""},
		{[]string{"gate", "scan", "2A"}, "off\n"},
		{[]string{"bypass", "scan", "tuner"}, "off\n"},
		{[]string{"bypass", "enact", "2B/8", "on"}, ""},
		{[]string{"bypass", "scan", "2B/8"}, "on\n"},
		{[]string{"param", "scan", "2B/8", "1"}, "0.5\n"},
		{[]string{"param", "enact", "tuner", "1", "0.75"}, ""},
		{[]string{"param", "scan", "2B/8", "1"}, "0.75\n"},
		{[]string{"dirty", "scan"}, "yes\n"},
	}
	for _, s := range steps {
		code, out, errOut := invoke(t, r, cfg, s.args...)
		if code != 0 || out != s.out {
			t.Fatalf("%v: %d %q %q, want %q", s.args, code, out, errOut, s.out)
		}
	}
	if c.attempts.Load() != 1 {
		t.Fatalf("direct mode must connect once and reuse the session, connected %d times", c.attempts.Load())
	}
}

func TestSpiritErrors(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"mute", "scan", "guitar"}, 2, `ROW "guitar" is not a row`},
		{[]string{"connection", "enact", "active"}, 0, ""},
		{[]string{"bypass", "scan", "1A/1"}, 1, "no block at 1A/1"},
		{[]string{"param", "scan", "2B/8", "9"}, 2, `has no parameter "9"`},
		{[]string{"scene", "enact", "Z"}, 2, "is not one of"},
		{[]string{"param", "enact", "2B/8", "1", "2"}, 2, "takes a number from 0 to 1"},
		{[]string{"connection", "enact", "paused"}, 1, "pausing needs the daemon"},
		{[]string{"preset", "enact", "1.5"}, 2, "not a step of 1"},
	} {
		code, _, errOut := invoke(t, r, cfg, tc.args...)
		if code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q, want %d %q", tc.args, code, errOut, tc.code, tc.want)
		}
	}
	invoke(t, r, cfg, "preset", "enact", "0")
	if code, _, errOut := invoke(t, r, cfg, "preset", "previous"); code != 1 || !strings.Contains(errOut, "first preset") {
		t.Errorf("previous at 0: %d %q", code, errOut)
	}
	c.last().fail = fmt.Errorf("no echo: %w", quadcortex.ErrUnconfirmedWrite)
	if code, _, _ := invoke(t, r, cfg, "scene", "enact", "A"); code != 3 {
		t.Errorf("an unconfirmed write must exit 3, got %d", code)
	}
	c.last().fail = errors.New("rejected")
	if code, _, _ := invoke(t, r, cfg, "scene", "enact", "A"); code != 1 {
		t.Errorf("a failed write must exit 1, got %d", code)
	}
	c.fail.Store(true)
	r2 := testRig(c)
	if code, _, errOut := invoke(t, r2, cfg, "scene", "scan"); code != 1 || !strings.Contains(errOut, "no Quad Cortex found") {
		t.Errorf("no unit: %d %q", code, errOut)
	}
}

// A bypass the unit shows already is not written: it would not answer. What
// the unit may change without telling is always written.
func TestABypassThatShowsAlreadyIsNotWritten(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	writes := func(args ...string) int {
		t.Helper()
		before := 0
		if d := c.last(); d != nil {
			before = d.writes
		}
		if code, _, errOut := invoke(t, r, cfg, args...); code != 0 {
			t.Fatalf("%v = %d %q", args, code, errOut)
		}
		return c.last().writes - before
	}
	if n := writes("bypass", "enact", "2B/8", "off"); n != 0 || c.last().Dirty() {
		t.Errorf("a bypass already off: %d writes", n)
	}
	for _, args := range [][]string{{"bypass", "enact", "2B/8", "on"}, {"param", "enact", "2B/8", "1", "0.6"}, {"gate", "enact", "2A", "on"}} {
		if n := writes(args...); n != 1 {
			t.Errorf("%v: %d writes, want 1", args, n)
		}
	}
}

// A command spoken while a preset is being recalled decides by what that
// preset brings, not by what stood before.
func TestACommandWaitsForTheRecallUnderWay(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	invoke(t, r, cfg, "bypass", "enact", "2B/8", "on")
	d := c.last()
	d.recalling = make(chan struct{})
	d.brings = func() {
		b := d.blocks[quadcortex.Cell{Row: quadcortex.Row2B, Column: 7}]
		b.Bypassed = false
		d.blocks[b.Cell] = b
	}
	recalled := make(chan int, 1)
	go func() {
		code, _, _ := invoke(t, r, cfg, "preset", "next", "--consent")
		recalled <- code
	}()
	waitFor(t, "the recall", func() bool { return len(r.acting) == 1 })
	set := make(chan int, 1)
	go func() {
		code, _, _ := invoke(t, r, cfg, "bypass", "enact", "2B/8", "on")
		set <- code
	}()
	select {
	case <-set:
		t.Error("the bypass was told done while the recall was under way")
	case <-time.After(50 * time.Millisecond):
	}
	close(d.recalling)
	if a, b := <-recalled, <-set; a != 0 || b != 0 {
		t.Fatalf("recall %d, bypass %d", a, b)
	}
	if b, _ := d.Block(quadcortex.Cell{Row: quadcortex.Row2B, Column: 7}); !b.Bypassed {
		t.Error("the block is not bypassed after both")
	}
}

func TestCompleters(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	code, out, _ := invoke(t, r, cfg, "__complete", "mute", "scan", "")
	if code != 0 || !strings.HasPrefix(out, "1A\n1B\n2A\n2B\nmic\trow 2B\n") {
		t.Fatalf("rows = %d %q", code, out)
	}
	// Not connected yet: only the aliases, and no waiting.
	if _, out, _ := invoke(t, r, cfg, "__complete", "bypass", "scan", ""); out != "tuner\tcell 2B/8\n:36\n" {
		t.Fatalf("cells before connecting = %q", out)
	}
	invoke(t, r, cfg, "scene", "scan") // connects
	if _, out, _ := invoke(t, r, cfg, "__complete", "bypass", "scan", ""); !strings.Contains(out, "2B/8\tmodel 16005\n") {
		t.Fatalf("cells when connected = %q", out)
	}
}

func TestLexiconFollowsTheContract(t *testing.T) {
	r, cfg := testRig(&connector{}), testConfig(t)
	code, out, errOut := invoke(t, r, cfg, "lex", "expound")
	if code != 0 || !strings.Contains(out, `"name": "quad-cortex"`) || !strings.Contains(out, `"machine-spirits"`) {
		t.Fatalf("expound = %d %q %q", code, out, errOut)
	}
	if _, err := program(r, cfg).Lexicon(); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestRigReconnectsPausesAndResumes(t *testing.T) {
	c := &connector{}
	r := testRig(c)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	daemon := lexmechanic.WithDaemon(context.Background())
	d, err := r.device(daemon)
	if err != nil {
		t.Fatal(err)
	}
	first := d.(*fakeDevice)

	first.unplug(errors.New("unplugged"))
	waitFor(t, "a reconnect", func() bool { return c.attempts.Load() == 2 && r.current() != nil })
	if !first.closed.Load() {
		t.Fatal("a session that ended by itself must be closed: it holds the unit's lock")
	}
	if r.current() == device(first) {
		t.Fatal("still holding the unplugged session")
	}

	if err := r.setPaused(daemon, true); err != nil {
		t.Fatal(err)
	}
	if !c.last().closed.Load() {
		t.Fatal("pausing must close the session to release the unit")
	}
	if _, err := r.device(daemon); !errors.Is(err, errPaused) {
		t.Fatalf("device while paused = %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if c.attempts.Load() != 2 {
		t.Fatal("a paused rig must not reconnect")
	}
	if err := r.setPaused(daemon, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.device(daemon); err != nil {
		t.Fatalf("after resuming: %v", err)
	}
	if c.attempts.Load() != 3 {
		t.Fatalf("attempts = %d, want 3", c.attempts.Load())
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("run = %v", err)
	}
	if !c.last().closed.Load() {
		t.Fatal("stopping the daemon must close the session")
	}
}

// While the daemon waits after a failed attempt, commands fail at once; they
// only wait for an attempt in progress.
func TestCommandsFailFastWhileTheUnitIsAbsent(t *testing.T) {
	c := &connector{}
	c.fail.Store(true)
	r := testRig(c)
	r.connectWait, r.minBackoff, r.maxBackoff = 5*time.Second, 200*time.Millisecond, 200*time.Millisecond
	daemon := lexmechanic.WithDaemon(context.Background())
	ctx, cancel := context.WithCancel(daemon)
	defer cancel()
	go r.Run(ctx)
	start := time.Now()
	for range 20 { // the first may wait for the first attempt
		if _, err := r.device(daemon); err == nil || !strings.Contains(err.Error(), "no Quad Cortex found") {
			t.Fatalf("err = %v, want the last connection error", err)
		}
	}
	if d := time.Since(start); d > 150*time.Millisecond {
		t.Fatalf("20 commands took %v with the unit absent", d)
	}
	if n := c.attempts.Load(); n != 1 {
		t.Fatalf("a failed attempt must not cut its own backoff short: %d attempts", n)
	}
	c.fail.Store(false)
	waitFor(t, "the unit to be found", func() bool { _, err := r.device(daemon); return err == nil })
}

func TestCommandsWaitForAnAttemptInProgress(t *testing.T) {
	started, finish := make(chan struct{}), make(chan error)
	r := newRig(func(context.Context) (device, error) {
		started <- struct{}{}
		if err := <-finish; err != nil {
			return nil, err
		}
		return newFakeDevice(), nil
	}, quiet)
	r.minBackoff = time.Millisecond
	daemon := lexmechanic.WithDaemon(context.Background())
	ctx, cancel := context.WithCancel(daemon)
	defer cancel()
	go r.Run(ctx)
	command := func() <-chan error {
		got := make(chan error, 1)
		go func() { _, err := r.device(daemon); got <- err }()
		select {
		case err := <-got:
			t.Fatalf("did not wait for the attempt: %v", err)
		case <-time.After(30 * time.Millisecond):
		}
		return got
	}
	<-started
	got := command()
	finish <- errors.New("handshake failed")
	if err := <-got; err == nil || !strings.Contains(err.Error(), "handshake failed") {
		t.Fatalf("after the attempt failed: %v", err)
	}
	<-started
	got = command()
	finish <- nil
	if err := <-got; err != nil {
		t.Fatalf("after the attempt succeeded: %v", err)
	}
}

func TestPresetRecallAsksBeforeDiscardingChanges(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	check := func(code int, out string, args ...string) {
		t.Helper()
		if gotCode, gotOut, errOut := invoke(t, r, cfg, args...); gotCode != code || gotOut != out {
			t.Fatalf("%v = %d %q (%s), want %d %q", args, gotCode, gotOut, errOut, code, out)
		}
	}
	const question = "Recalling another preset discards the unsaved changes to \"Lead\".\n"
	// Clean: no question, and foreseeing changes nothing.
	check(0, "Would recall the preset at position 5 of \"Demo\".\n", "preset", "enact", "5", "--foresee")
	check(0, "2\n", "preset", "scan")
	check(0, "", "preset", "next")
	check(0, "3\n", "preset", "scan")
	// Dirty: every way to recall asks, and nothing changes until consent.
	check(0, "", "mute", "enact", "2B", "on")
	check(4, question, "preset", "next")
	check(4, question, "preset", "previous")
	check(4, question, "preset", "enact", "5")
	check(4, question, "preset", "enact", "5", "--foresee")
	check(0, "Would recall the preset at position 5 of \"Demo\".\n", "preset", "enact", "5", "--foresee", "--consent")
	check(0, "Would change nothing: that preset is already loaded.\n", "preset", "enact", "3", "--foresee")
	check(0, "", "preset", "enact", "3") // the loaded one: nothing to discard
	check(0, "3\n", "preset", "scan")
	check(0, "yes\n", "dirty", "scan")
	check(0, "", "preset", "enact", "5", "--consent")
	check(0, "5\n", "preset", "scan")
	check(0, "no\n", "dirty", "scan")
	// Only commands that can foresee offer it.
	check(2, "", "mute", "enact", "2B", "off", "--foresee")
	check(0, "on\n", "mute", "scan", "2B")
}

// The unit reports unsaved changes a while after an edit. A recall in that
// gap must still ask.
func TestRecallRightAfterAnEditAsks(t *testing.T) {
	for _, edit := range [][]string{
		{"mute", "enact", "2B", "on"}, {"gate", "enact", "2A", "off"},
		{"bypass", "enact", "2B/8", "on"}, {"param", "enact", "2B/8", "1", "0.1"},
	} {
		c := &connector{}
		r, cfg := testRig(c), testConfig(t)
		r.settle = 2 * time.Second
		invoke(t, r, cfg, "scene", "scan") // connects
		d := c.last()
		d.dirtyAfter = 100 * time.Millisecond
		if code, _, errOut := invoke(t, r, cfg, edit...); code != 0 {
			t.Fatalf("%v = %d %q", edit, code, errOut)
		}
		if d.Dirty() {
			t.Fatal("the fake unit reported the edit too early for this test")
		}
		start := time.Now()
		if code, _, _ := invoke(t, r, cfg, "preset", "next"); code != 4 || d.Preset().Position != 2 {
			t.Errorf("recall right after %v = %d, position %d; want 4 and 2", edit, code, d.Preset().Position)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("waited %v although the unit reported after 100ms", took)
		}
	}
}

// An edit that leaves nothing unsaved only delays the recall until the
// report would have been due; consent doesn't wait at all.
func TestRecallWaitsOnlyWhileAReportIsDue(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)
	r.settle = 150 * time.Millisecond
	invoke(t, r, cfg, "scene", "scan")
	c.last().dirtyAfter = time.Hour // never reported
	timed := func(args ...string) time.Duration {
		t.Helper()
		start := time.Now()
		if code, _, errOut := invoke(t, r, cfg, args...); code != 0 {
			t.Fatalf("%v = %d %q", args, code, errOut)
		}
		return time.Since(start)
	}
	timed("mute", "enact", "2B", "on")
	if d := timed("preset", "next", "--consent"); d > 100*time.Millisecond {
		t.Errorf("with consent, the recall waited %v", d)
	}
	timed("mute", "enact", "2B", "off")
	if d := timed("preset", "next"); d < 100*time.Millisecond {
		t.Errorf("the recall waited only %v after an edit", d)
	}
	if d := timed("preset", "next"); d > 100*time.Millisecond {
		t.Errorf("without a recent edit, the recall waited %v", d)
	}
}

// lastError reads why the rig waits, which decides between failing fast and
// waiting for an attempt.
func (r *rig) lastError() error { r.mu.Lock(); defer r.mu.Unlock(); return r.lastErr }

func TestOldErrorsDontFailNewCommands(t *testing.T) {
	daemon := lexmechanic.WithDaemon(context.Background())
	start := func(r *rig) {
		ctx, cancel := context.WithCancel(daemon)
		done := make(chan struct{})
		go func() { r.Run(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done })
	}
	// A short session is followed by a wait: commands fail fast, with its end.
	c := &connector{}
	r := testRig(c)
	r.minBackoff, r.maxBackoff, r.minSession = time.Hour, time.Hour, time.Hour
	start(r)
	if _, err := r.device(daemon); err != nil {
		t.Fatal(err)
	}
	c.last().unplug(errors.New("unplugged"))
	waitFor(t, "the session to end", func() bool { return r.current() == nil })
	if _, err := r.device(daemon); err == nil || !strings.Contains(err.Error(), "unplugged") {
		t.Errorf("after a short session: %v", err)
	}
	// Pausing and resuming tries again at once: no old error may be left.
	if err := r.setPaused(daemon, true); err != nil {
		t.Fatal(err)
	}
	if err := r.lastError(); err != nil {
		t.Errorf("old error while paused: %v", err)
	}
	if err := r.setPaused(daemon, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.device(daemon); err != nil {
		t.Errorf("right after resuming: %v", err)
	}

	// After a long session the next attempt follows at once: commands wait.
	attempts := make(chan chan device)
	r2 := newRig(func(ctx context.Context) (device, error) {
		got := make(chan device)
		select {
		case attempts <- got:
			return <-got, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, quiet)
	r2.minSession = 0
	start(r2)
	first := newFakeDevice()
	(<-attempts) <- first
	if _, err := r2.device(daemon); err != nil {
		t.Fatal(err)
	}
	first.unplug(errors.New("unplugged"))
	waitFor(t, "the session to end", func() bool { return r2.current() == nil })
	if err := r2.lastError(); err != nil {
		t.Errorf("error left after a long session: %v", err)
	}
	(<-attempts) <- newFakeDevice()
	if _, err := r2.device(daemon); err != nil {
		t.Errorf("after a long session: %v", err)
	}
}

func TestConfig(t *testing.T) {
	missing, err := loadConfig(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(missing.rows) != 0 {
		t.Fatalf("missing config = %+v, %v", missing, err)
	}
	for name, body := range map[string]string{
		"alias is a row":  `{"rows": {"2B": "1A"}}`,
		"bad row target":  `{"rows": {"mic": "3C"}}`,
		"alias is a cell": `{"cells": {"1A/1": "2B/8"}}`,
		"bad cell target": `{"cells": {"x": "9Z/1"}}`,
		"not json":        `{`,
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		os.WriteFile(path, []byte(body), 0o600)
		if _, err := loadConfig(path); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	t.Setenv("QUAD_CORTEX_CONFIG", "/etc/qc.json")
	if configPath() != "/etc/qc.json" {
		t.Fatal("QUAD_CORTEX_CONFIG must win")
	}
	t.Setenv("QUAD_CORTEX_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if configPath() != "/xdg/quad-cortex/config.json" {
		t.Fatalf("configPath = %q", configPath())
	}
}

// A broken config names the line to mend, and every alias it takes away says so.
func TestABrokenConfigIsTold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for body, want := range map[string]string{
		"{\n  \"rows\": {\n    \"mic-1\": \"2A\"\n    \"mic-2\": \"2B\"\n  }\n}": ":4:5: invalid character",
		"{\n  \"rows\": {\"mic\": 2}\n}":                                         ":2:",
		"{":                                                                      ":1:",
		"":                                                                       ":1:1: ",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := loadConfig(path)
		if err == nil || !strings.Contains(err.Error(), path+want) {
			t.Errorf("%q: %v, want %q", body, err, want)
			continue
		}
		cfg := &config{fault: err}
		cfg.resolve()
		for _, args := range [][]string{{"mute", "scan", "mic-1"}, {"bypass", "scan", "drive"}} {
			code, _, errOut := invoke(t, testRig(&connector{}), cfg, args...)
			if code != 2 || !strings.Contains(errOut, "the config is broken: "+path+want) {
				t.Errorf("%q: exit %d, %s", args, code, errOut)
			}
		}
	}
}

func TestResumeRetriesPromptly(t *testing.T) {
	c := &connector{}
	c.fail.Store(true)
	r := testRig(c)
	r.minBackoff, r.maxBackoff = 10*time.Millisecond, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	// Let the backoff grow well past the test's patience.
	waitFor(t, "several attempts", func() bool { return c.attempts.Load() >= 6 })
	daemon := lexmechanic.WithDaemon(context.Background())
	r.setPaused(daemon, true)
	c.fail.Store(false)
	r.setPaused(daemon, false)
	waitFor(t, "a prompt reconnect after resuming", func() bool { return r.current() != nil })
}

func TestReviewFixes(t *testing.T) {
	c := &connector{}
	r, cfg := testRig(c), testConfig(t)

	// Parameters scan back exactly as enacted, despite float32 storage.
	if code, _, _ := invoke(t, r, cfg, "param", "enact", "2B/8", "1", "0.1"); code != 0 {
		t.Fatal("param enact failed")
	}
	if _, out, _ := invoke(t, r, cfg, "param", "scan", "2B/8", "1"); out != "0.1\n" {
		t.Fatalf("param scan after 0.1 = %q", out)
	}
	// Enacting the loaded preset changes nothing (no reload, no lost edits).
	d := c.last()
	d.mu.Lock()
	d.dirty = false
	d.mu.Unlock()
	if code, _, _ := invoke(t, r, cfg, "preset", "enact", "2"); code != 0 || d.Dirty() {
		t.Fatalf("preset enact at the current position reloaded it: %d dirty=%v", code, d.Dirty())
	}
	// An unknown preset can't be scanned.
	d.mu.Lock()
	d.preset = quadcortex.PresetRef{}
	d.mu.Unlock()
	if code, _, errOut := invoke(t, r, cfg, "preset", "scan"); code != 1 || !strings.Contains(errOut, "unknown") {
		t.Fatalf("preset scan without a setlist = %d %q", code, errOut)
	}
}

func TestDaemonCommandsNeverConnectOnTheirOwn(t *testing.T) {
	c := &connector{}
	r := testRig(c)
	daemon := lexmechanic.WithDaemon(context.Background())
	got := make(chan error, 1)
	go func() { // a forwarded command arriving before Run has started
		_, err := r.device(daemon)
		got <- err
	}()
	time.Sleep(30 * time.Millisecond)
	if c.attempts.Load() != 0 {
		t.Fatal("a daemon command connected on its own")
	}
	ctx, cancel := context.WithCancel(daemon)
	defer cancel()
	go r.Run(ctx)
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if c.attempts.Load() != 1 {
		t.Fatalf("attempts = %d, want exactly 1", c.attempts.Load())
	}
}

// slowConnector blocks in connect until its context ends, like a handshake
// with an unresponsive unit, and remembers whether a session ended up open.
type slowConnector struct {
	started chan struct{}
	ended   atomic.Bool
}

func (s *slowConnector) connect(ctx context.Context) (device, error) {
	close(s.started)
	<-ctx.Done()
	s.ended.Store(true)
	return nil, ctx.Err()
}

func TestPauseCancelsAConnectInProgress(t *testing.T) {
	s := &slowConnector{started: make(chan struct{})}
	r := newRig(s.connect, quiet)
	daemon := lexmechanic.WithDaemon(context.Background())
	ctx, cancel := context.WithCancel(daemon)
	defer cancel()
	go r.Run(ctx)
	<-s.started
	if err := r.setPaused(daemon, true); err != nil {
		t.Fatal(err)
	}
	if !s.ended.Load() {
		t.Fatal("setPaused returned while the handshake still held the unit")
	}
}

func TestShortSessionsBackOff(t *testing.T) {
	var attempts atomic.Int32
	dying := func(context.Context) (device, error) {
		attempts.Add(1)
		d := newFakeDevice()
		d.unplug(errors.New("taken away again"))
		return d, nil
	}
	r := newRig(dying, quiet)
	r.minBackoff, r.maxBackoff, r.minSession = 20*time.Millisecond, time.Second, time.Hour
	ctx, cancel := context.WithCancel(lexmechanic.WithDaemon(context.Background()))
	go r.Run(ctx)
	time.Sleep(300 * time.Millisecond)
	cancel()
	// 20+40+80+160 ms fit into 300 ms: about five attempts, not hundreds.
	if n := attempts.Load(); n < 2 || n > 7 {
		t.Fatalf("attempts in 300ms = %d, want a backing-off handful", n)
	}
}

// A pause racing with a connect that succeeds must never return while a
// session is open, however the two interleave.
func TestPauseNeverLeavesASessionOpen(t *testing.T) {
	for range 300 {
		c := &connector{}
		r := testRig(c)
		daemon := lexmechanic.WithDaemon(context.Background())
		ctx, cancel := context.WithCancel(daemon)
		done := make(chan struct{})
		go func() { r.Run(ctx); close(done) }()
		var wg sync.WaitGroup
		for range 2 { // the second pause must wait for the release as well
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := r.setPaused(daemon, true); err != nil {
					t.Error(err)
				}
				if d := c.last(); d != nil && !d.closed.Load() {
					t.Error("setPaused returned with a session open")
				}
			}()
		}
		wg.Wait()
		cancel()
		<-done
		if t.Failed() {
			return
		}
	}
}

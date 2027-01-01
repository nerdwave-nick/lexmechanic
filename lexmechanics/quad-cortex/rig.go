package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/go-quadcortex/coros4.2.0/hidraw"
)

// device is what the lexmechanic needs from a Quad Cortex session. The real
// one wraps *quadcortex.Device; tests use a fake.
type device interface {
	Scene() quadcortex.Scene
	Preset() quadcortex.PresetRef
	Dirty() bool
	OutputMuted(quadcortex.Row) bool
	NoiseGate(quadcortex.Row) bool
	Block(quadcortex.Cell) (block, bool)
	Blocks() []block

	SetScene(context.Context, quadcortex.Scene) error
	RecallPreset(context.Context, quadcortex.PresetRef) error
	SetOutputMuted(context.Context, quadcortex.Row, bool) error
	SetNoiseGate(context.Context, quadcortex.Row, bool) error
	SetBypass(context.Context, quadcortex.Cell, bool) error
	SetParameter(context.Context, quadcortex.Cell, int, float64) error

	Done() <-chan struct{}
	Err() error
	Close() error
}

// block is the part of a grid block the lexmechanic shows.
type block struct {
	Cell     quadcortex.Cell
	Model    quadcortex.ModelID
	Bypassed bool
	Params   map[int]float64 // value in the active scene, by index
}

// session adapts *quadcortex.Device to device.
type session struct{ *quadcortex.Device }

func (s session) Scene() quadcortex.Scene           { return s.State().Scene }
func (s session) Preset() quadcortex.PresetRef      { return s.State().Preset }
func (s session) Dirty() bool                       { return s.State().Dirty }
func (s session) OutputMuted(r quadcortex.Row) bool { return s.State().OutputMuted(r) }
func (s session) NoiseGate(r quadcortex.Row) bool   { return s.State().NoiseGate(r) }
func (s session) Block(c quadcortex.Cell) (block, bool) {
	b, ok := s.State().Block(c)
	return toBlock(b), ok
}

func (s session) Blocks() []block {
	var out []block
	for _, b := range s.State().Blocks() {
		out = append(out, toBlock(b))
	}
	return out
}

func toBlock(b quadcortex.Block) block {
	params := make(map[int]float64, len(b.Params))
	for _, p := range b.Params {
		params[p.Index] = p.Value
	}
	return block{Cell: b.Cell, Model: b.Model, Bypassed: b.Bypassed, Params: params}
}

// connectUSB opens the Quad Cortex over hidraw and connects to it.
func connectUSB(ctx context.Context) (device, error) {
	t, err := hidraw.Open()
	if err != nil {
		return nil, err
	}
	d, err := quadcortex.Connect(ctx, t)
	if err != nil {
		t.Close() // Connect leaves the transport to the caller on failure
		return nil, err
	}
	return session{d}, nil
}

// rig holds the connection to the unit. In the daemon, Run keeps it
// connected, reconnecting after the unit disappears, and it can be paused
// to release the unit for Cortex Control. Without a daemon, device connects
// on demand and Close disconnects.
type rig struct {
	connect func(context.Context) (device, error)
	logf    func(format string, args ...any)
	// connectWait bounds how long a command waits for the daemon to
	// (re)connect; minBackoff and maxBackoff bound the delay between
	// connection attempts.
	connectWait, minBackoff, maxBackoff time.Duration

	mu      sync.Mutex
	dev     device
	paused  bool
	serving bool
	lastErr error
	changed chan struct{} // closed and replaced on every change
}

func newRig(connect func(context.Context) (device, error), logf func(string, ...any)) *rig {
	return &rig{connect: connect, logf: logf, connectWait: 10 * time.Second, minBackoff: time.Second, maxBackoff: 30 * time.Second, changed: make(chan struct{})}
}

// notify wakes everyone waiting for a change. Call with mu held.
func (r *rig) notify() {
	close(r.changed)
	r.changed = make(chan struct{})
}

var errPaused = errors.New("the connection is paused; run 'quad-cortex connection enact active' to resume")

// Run keeps the unit connected until ctx ends.
func (r *rig) Run(ctx context.Context) error {
	r.mu.Lock()
	r.serving = true
	r.mu.Unlock()
	defer r.Close()

	backoff := r.minBackoff
	for {
		r.mu.Lock()
		dev, paused, changed := r.dev, r.paused, r.changed
		r.mu.Unlock()

		switch {
		case paused:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
			}
			backoff = r.minBackoff // resumed: try again promptly
		case dev == nil:
			d, err := r.connect(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.mu.Lock()
				r.lastErr = err
				r.mu.Unlock()
				r.logf("connecting: %v (retrying in %v)", err, backoff)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-changed: // paused or resumed meanwhile
					backoff = r.minBackoff
					continue
				case <-time.After(backoff):
				}
				backoff = min(2*backoff, r.maxBackoff)
				continue
			}
			backoff = r.minBackoff
			r.mu.Lock()
			if r.paused { // paused while connecting
				r.mu.Unlock()
				d.Close()
				continue
			}
			r.dev, r.lastErr = d, nil
			r.notify()
			r.mu.Unlock()
			r.logf("connected")
		default:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
			case <-dev.Done():
				r.mu.Lock()
				if r.dev == dev {
					r.dev, r.lastErr = nil, dev.Err()
					r.notify()
				}
				r.mu.Unlock()
				r.logf("disconnected: %v", dev.Err())
			}
		}
	}
}

// device returns the connected unit. In the daemon it waits up to
// connectWait for a (re)connection; without a daemon it connects itself.
func (r *rig) device(ctx context.Context) (device, error) {
	deadline := time.After(r.connectWait)
	for {
		r.mu.Lock()
		dev, paused, serving, lastErr, changed := r.dev, r.paused, r.serving, r.lastErr, r.changed
		r.mu.Unlock()
		switch {
		case paused:
			return nil, errPaused
		case dev != nil:
			return dev, nil
		case !serving:
			d, err := r.connect(ctx)
			if err != nil {
				return nil, fmt.Errorf("connecting: %w", err)
			}
			r.mu.Lock()
			r.dev = d
			r.mu.Unlock()
			return d, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		case <-deadline:
			if lastErr != nil {
				return nil, fmt.Errorf("not connected to the Quad Cortex: %w", lastErr)
			}
			return nil, errors.New("not connected to the Quad Cortex")
		}
	}
}

// current returns the connected unit without waiting, or nil.
func (r *rig) current() device {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dev
}

// setPaused pauses (closing the session, releasing the unit) or resumes the
// connection. Only the daemon can keep a connection paused.
func (r *rig) setPaused(paused bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.serving {
		return errors.New("pausing needs the daemon ('quad-cortex lex serve')")
	}
	if r.paused == paused {
		return nil
	}
	r.paused = paused
	if paused && r.dev != nil {
		r.dev.Close()
		r.dev = nil
	}
	r.notify()
	if paused {
		r.logf("paused: the unit is released")
	} else {
		r.logf("resumed")
	}
	return nil
}

func (r *rig) isPaused() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paused
}

// Close disconnects from the unit.
func (r *rig) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dev != nil {
		r.dev.Close()
		r.dev = nil
	}
}

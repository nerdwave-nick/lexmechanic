package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/lexmechanic"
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

// rig holds the connection to the unit. In the daemon, Run keeps it
// connected, reconnecting after the unit disappears, and it can be paused
// to release the unit for Cortex Control. Without a daemon, device connects
// on demand and Close disconnects.
type rig struct {
	connect func(context.Context) (device, error)
	logf    func(format string, args ...any)
	// connectWait bounds how long a command in the daemon waits for a
	// (re)connection. minBackoff and maxBackoff bound the delay between
	// attempts; the delay only starts over after a session that lasted
	// minSession, so a session that keeps dying quickly can't make the
	// daemon reconnect in a tight loop.
	connectWait, minBackoff, maxBackoff, minSession time.Duration

	mu            sync.Mutex
	dev           device
	paused        bool
	lastErr       error
	changed       chan struct{}      // closed and replaced on every change
	cancelConnect context.CancelFunc // the daemon's attempt in progress, if any
	connecting    chan struct{}      // closed when that attempt has ended
}

func newRig(connect func(context.Context) (device, error), logf func(string, ...any)) *rig {
	return &rig{
		connect: connect, logf: logf,
		connectWait: 10 * time.Second, minBackoff: time.Second, maxBackoff: 30 * time.Second, minSession: 10 * time.Second,
		changed: make(chan struct{}),
	}
}

// notify wakes everyone waiting for a change. Call with mu held.
func (r *rig) notify() {
	close(r.changed)
	r.changed = make(chan struct{})
}

var errPaused = errors.New("the connection is paused; run 'quad-cortex connection enact active' to resume")

// Run keeps the unit connected until ctx ends.
func (r *rig) Run(ctx context.Context) error {
	defer r.Close()
	backoff := r.minBackoff
	wait := func(changed <-chan struct{}) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
			backoff = r.minBackoff // paused or resumed: try again promptly
		case <-time.After(backoff):
			backoff = min(2*backoff, r.maxBackoff)
		}
		return nil
	}
	for {
		r.mu.Lock()
		dev, paused, changed := r.dev, r.paused, r.changed
		r.mu.Unlock()

		if paused {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
				backoff = r.minBackoff
			}
			continue
		}
		if dev == nil {
			d, err := r.attempt(ctx)
			switch {
			case ctx.Err() != nil:
				if d != nil {
					d.Close()
				}
				return ctx.Err()
			case err != nil:
				r.mu.Lock()
				paused := r.paused
				if !paused {
					r.lastErr = err
				}
				r.mu.Unlock()
				if !paused {
					r.logf("connecting: %v (retrying in %v)", err, backoff)
				}
				if err := wait(changed); err != nil {
					return err
				}
				continue
			}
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
			dev = d
		}

		since := time.Now()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
			continue
		case <-dev.Done():
		}
		r.mu.Lock()
		ours := r.dev == dev // false when a pause closed it
		if ours {
			r.dev, r.lastErr = nil, dev.Err()
			r.notify()
		}
		changed = r.changed
		r.mu.Unlock()
		if !ours {
			continue
		}
		r.logf("disconnected: %v", dev.Err())
		if time.Since(since) >= r.minSession {
			backoff = r.minBackoff
			continue
		}
		if err := wait(changed); err != nil {
			return err
		}
	}
}

// attempt connects once, in a way a pause can cancel.
func (r *rig) attempt(ctx context.Context) (device, error) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	r.mu.Lock()
	r.cancelConnect, r.connecting = cancel, done
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.cancelConnect, r.connecting = nil, nil
		r.mu.Unlock()
		cancel()
		close(done)
	}()
	d, err := r.connect(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	paused := r.paused
	r.mu.Unlock()
	if paused { // release the unit before a waiting pause returns
		d.Close()
		return nil, errPaused
	}
	return d, nil
}

// device returns the connected unit. In the daemon it waits up to
// connectWait for a (re)connection; otherwise it connects itself.
func (r *rig) device(ctx context.Context) (device, error) {
	inDaemon := lexmechanic.InDaemon(ctx)
	deadline := time.After(r.connectWait)
	for {
		r.mu.Lock()
		dev, paused, lastErr, changed := r.dev, r.paused, r.lastErr, r.changed
		r.mu.Unlock()
		switch {
		case paused:
			return nil, errPaused
		case dev != nil:
			return dev, nil
		case !inDaemon:
			d, err := r.connect(ctx)
			if err != nil {
				return nil, fmt.Errorf("connecting: %w", err)
			}
			r.mu.Lock()
			if r.dev != nil { // someone else connected meanwhile: keep theirs
				existing := r.dev
				r.mu.Unlock()
				d.Close()
				return existing, nil
			}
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

// setPaused pauses (closing the session and releasing the unit) or resumes
// the connection, and returns once the unit is released. Only the daemon
// can keep a connection paused.
func (r *rig) setPaused(ctx context.Context, paused bool) error {
	r.mu.Lock()
	if r.paused == paused {
		r.mu.Unlock()
		return nil
	}
	if !lexmechanic.InDaemon(ctx) {
		r.mu.Unlock()
		return errors.New("pausing needs the daemon ('quad-cortex lex serve')")
	}
	r.paused = paused
	dev := r.dev
	cancelConnect, connecting := r.cancelConnect, r.connecting
	if paused {
		r.dev = nil
	}
	r.notify()
	r.mu.Unlock()

	if !paused {
		r.logf("resumed")
		return nil
	}
	if dev != nil {
		dev.Close()
	}
	if cancelConnect != nil { // stop a handshake in progress and wait for it
		cancelConnect()
		select {
		case <-connecting:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.logf("paused: the unit is released")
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
	dev := r.dev
	r.dev = nil
	r.mu.Unlock()
	if dev != nil {
		dev.Close()
	}
}

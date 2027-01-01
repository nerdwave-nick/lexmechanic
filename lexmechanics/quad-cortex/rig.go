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
	releasing     chan struct{}      // non-nil while a pause releases the unit; then closed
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
			err := r.attempt(ctx)
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case err == nil:
				r.logf("connected")
				continue
			case !errors.Is(err, errPaused):
				r.logf("connecting: %v (retrying in %v)", err, backoff)
			}
			if err := wait(changed); err != nil {
				return err
			}
			continue
		}

		since := time.Now()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
			continue
		case <-dev.Done():
		}
		// Close even a session that ended by itself: it still holds the lock
		// on the unit, which would make the next attempt fail.
		cause := dev.Err()
		dev.Close()
		r.mu.Lock()
		ours := r.dev == dev // false when a pause closed it
		if ours {
			r.dev, r.lastErr = nil, cause
			r.notify()
		}
		changed = r.changed
		r.mu.Unlock()
		if !ours {
			continue
		}
		r.logf("disconnected: %v", cause)
		if time.Since(since) >= r.minSession {
			backoff = r.minBackoff
			continue
		}
		if err := wait(changed); err != nil {
			return err
		}
	}
}

// attempt connects once, in a way a pause can cancel, and installs the
// session. A pause sees either the attempt, which then closes its session
// before it ends, or the installed session; never a gap between the two.
func (r *rig) attempt(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	r.mu.Lock()
	if r.paused { // since Run last looked
		r.mu.Unlock()
		return errPaused
	}
	r.cancelConnect, r.connecting = cancel, done
	r.mu.Unlock()

	d, err := r.connect(ctx)

	r.mu.Lock()
	r.cancelConnect, r.connecting = nil, nil
	paused := r.paused
	if err == nil && !paused {
		r.dev, r.lastErr = d, nil
		r.notify()
	}
	if err != nil && !paused {
		r.lastErr = err
	}
	r.mu.Unlock()
	switch {
	case err == nil && paused:
		d.Close()
		return errPaused
	case paused:
		return errPaused
	}
	return err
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
	for r.releasing != nil { // let a pause in progress finish first
		releasing := r.releasing
		r.mu.Unlock()
		select {
		case <-releasing:
		case <-ctx.Done():
			return ctx.Err()
		}
		r.mu.Lock()
	}
	if r.paused == paused {
		r.mu.Unlock()
		return nil
	}
	if !lexmechanic.InDaemon(ctx) {
		r.mu.Unlock()
		return errors.New("pausing needs the daemon ('quad-cortex lex serve')")
	}
	r.paused = paused
	r.notify()
	if !paused {
		r.mu.Unlock()
		r.logf("resumed")
		return nil
	}
	dev, cancelConnect, connecting := r.dev, r.cancelConnect, r.connecting
	r.dev = nil
	released := make(chan struct{})
	r.releasing = released
	r.mu.Unlock()

	// Release in the background, so it completes even if this caller leaves.
	go func() {
		if dev != nil {
			dev.Close()
		}
		if cancelConnect != nil { // stop a handshake in progress
			cancelConnect()
			<-connecting
		}
		r.logf("paused: the unit is released")
		r.mu.Lock()
		r.releasing = nil
		r.mu.Unlock()
		close(released)
	}()
	select {
	case <-released:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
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

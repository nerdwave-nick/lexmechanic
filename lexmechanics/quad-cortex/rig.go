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
	PresetName() string
	Dirty() bool
	OutputMuted(quadcortex.Row) bool
	NoiseGate(quadcortex.Row) bool
	Block(quadcortex.Cell) (block, bool)
	Blocks() []block
	Catalogue(context.Context) (*quadcortex.Catalogue, error)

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
	// Sources are what a parameter that chooses a sidechain source offers in
	// this preset, by index, in the unit's order.
	Sources map[int][]quadcortex.Source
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
	// settle is how long after an edit the unit may take to report that the
	// preset has unsaved changes (seen: 30–670 ms).
	settle time.Duration
	// relist is how long after a block was added or removed the unit may take
	// to send the new lists of sidechain sources (seen: 570 ms).
	relist time.Duration

	mu            sync.Mutex
	dev           device
	paused        bool
	lastErr       error              // why Run waits before its next attempt; nil otherwise
	changed       chan struct{}      // closed and replaced on every change
	cancelConnect context.CancelFunc // the daemon's attempt in progress, if any
	connecting    chan struct{}      // closed when that attempt has ended
	acting        chan struct{}      // holds one token while a command changes something
	editedAt      time.Time          // when a command last edited the preset
	releasing     chan struct{}      // non-nil while a pause releases the unit; then closed
}

func newRig(connect func(context.Context) (device, error), logf func(string, ...any)) *rig {
	return &rig{
		connect: connect, logf: logf,
		connectWait: 10 * time.Second, minBackoff: time.Second, maxBackoff: 30 * time.Second, minSession: 10 * time.Second, settle: time.Second, relist: 800 * time.Millisecond,
		changed: make(chan struct{}), acting: make(chan struct{}, 1),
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
			changed, err := r.attempt(ctx)
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case err == nil:
				r.logf("connected")
				continue
			case errors.Is(err, errPaused):
				backoff = r.minBackoff
				continue
			}
			r.logf("connecting: %v (retrying in %v)", err, backoff)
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
		if cause == nil {
			cause = errors.New("the session ended")
		}
		dev.Close()
		short := time.Since(since) < r.minSession
		r.mu.Lock()
		ours := r.dev == dev // false when a pause closed it
		if ours {
			r.dev = nil
			if short { // otherwise the next attempt follows at once
				r.lastErr = cause
			}
			r.notify()
		}
		changed = r.changed
		r.mu.Unlock()
		if !ours {
			continue
		}
		r.logf("disconnected: %v", cause)
		if !short {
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
// After a failure it returns the channel that announces the next change.
func (r *rig) attempt(ctx context.Context) (<-chan struct{}, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	r.mu.Lock()
	if r.paused { // since Run last looked
		r.mu.Unlock()
		return nil, errPaused
	}
	r.lastErr = nil
	r.cancelConnect, r.connecting = cancel, done
	r.mu.Unlock()

	d, err := r.connect(ctx)

	r.mu.Lock()
	r.cancelConnect, r.connecting = nil, nil
	paused := r.paused
	if err == nil && !paused {
		r.dev = d
		r.notify()
	}
	if err != nil && !paused { // tell the commands waiting for this attempt
		r.lastErr = err
		r.notify()
	}
	changed := r.changed
	r.mu.Unlock()
	switch {
	case err == nil && paused:
		d.Close()
		return nil, errPaused
	case paused:
		return nil, errPaused
	}
	return changed, err
}

// device returns the connected unit. In the daemon it waits up to
// connectWait for an attempt that is due or in progress, and fails at once
// while Run waits after a failed one. Otherwise it connects itself.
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
		case lastErr != nil:
			return nil, fmt.Errorf("not connected to the Quad Cortex: %w (the daemon keeps trying)", lastErr)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		case <-deadline:
			return nil, errors.New("still connecting to the Quad Cortex; try again shortly")
		}
	}
}

// turn waits until no other command changes the unit, and keeps others
// waiting until release is called.
func (r *rig) turn(ctx context.Context) (release func(), err error) {
	select {
	case r.acting <- struct{}{}:
		return func() { <-r.acting }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// edited notes that a command edited the live preset just now.
func (r *rig) edited() {
	r.mu.Lock()
	r.editedAt = time.Now()
	r.mu.Unlock()
}

// unsaved reports whether the live preset has unsaved changes. The unit says
// so only a while after an edit, so shortly after one a clean preset may just
// not be reported dirty yet: unsaved then waits until the report is due.
func (r *rig) unsaved(ctx context.Context, d device) (bool, error) {
	for {
		if d.Dirty() {
			return true, nil
		}
		r.mu.Lock()
		due := r.editedAt.Add(r.settle)
		r.mu.Unlock()
		left := time.Until(due)
		if left <= 0 {
			return d.Dirty(), nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-d.Done():
			return false, d.Err()
		case <-time.After(min(left, 10*time.Millisecond)):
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
	r.paused, r.lastErr = paused, nil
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

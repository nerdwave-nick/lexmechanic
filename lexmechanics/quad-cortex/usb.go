package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
	"github.com/nerdwave-nick/go-quadcortex/coros4.2.0/hidraw"
)

// session adapts *quadcortex.Device to device, and holds the lock on the
// unit's hidraw node while it lives.
type session struct {
	*quadcortex.Device
	lock *os.File
}

func (s session) Scene() quadcortex.Scene           { return s.State().Scene }
func (s session) Preset() quadcortex.PresetRef      { return s.State().Preset }
func (s session) PresetName() string                { return s.State().PresetName }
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

// Close ends the session, then releases the unit for others.
func (s session) Close() error {
	err := s.Device.Close()
	s.lock.Close()
	return err
}

func toBlock(b quadcortex.Block) block {
	params, sources := make(map[int]float64, len(b.Params)), map[int][]quadcortex.Source{}
	for _, p := range b.Params {
		params[p.Index] = p.Value
		if p.Sources != nil {
			sources[p.Index] = p.Sources
		}
	}
	return block{Cell: b.Cell, Model: b.Model, Bypassed: b.Bypassed, Params: params, Sources: sources}
}

var errUnitBusy = errors.New("another quad-cortex holds the unit (is the daemon running under a different socket?)")

// connectUSB finds the unit, takes an advisory lock on its hidraw node (so
// two quad-cortex processes never talk to it at once, whichever socket they
// use), opens it and connects.
func connectUSB(ctx context.Context) (device, error) {
	paths, err := hidraw.Find()
	if err != nil {
		return nil, err
	}
	switch len(paths) {
	case 0:
		return nil, hidraw.ErrNotFound
	case 1:
	default:
		return nil, fmt.Errorf("several Quad Cortex units found (%s); this lexmechanic drives one", strings.Join(paths, ", "))
	}
	lock, err := os.Open(paths[0])
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", paths[0], err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errUnitBusy
		}
		return nil, err
	}
	t, err := hidraw.OpenPath(paths[0])
	if err != nil {
		lock.Close()
		return nil, err
	}
	d, err := quadcortex.Connect(ctx, t)
	if err != nil {
		t.Close() // Connect leaves the transport to the caller on failure
		lock.Close()
		return nil, err
	}
	return session{Device: d, lock: lock}, nil
}

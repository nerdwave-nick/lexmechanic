// Command quad-cortex is the lexmechanic of the Neural DSP Quad Cortex
// (CorOS 4.2.0): scenes, presets, row mutes, noise gates, block bypass and
// parameters over USB, in the lexmechanic command shape.
//
//	quad-cortex lex serve            # keep the unit connected (systemd user unit)
//	quad-cortex scene scan           # → H
//	quad-cortex mute enact mic on    # with "mic" aliased to a row in the config
//	quad-cortex lex enlist           # tell servitor
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:]))
}

func run(ctx context.Context, args []string) int {
	cfg, err := loadConfig(configPath())
	if err != nil {
		// Keep help and the lex namespace usable; without aliases, commands
		// that use one fail with a usage error.
		fmt.Fprintf(os.Stderr, "quad-cortex: ignoring the config: %v\n", err)
		cfg = &config{fault: err}
		cfg.resolve()
	}
	journald := os.Getenv("JOURNAL_STREAM") != "" // journald adds its own timestamps
	logf := func(format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		if journald {
			fmt.Fprintln(os.Stderr, msg)
			return
		}
		fmt.Fprintf(os.Stderr, "%s quad-cortex: %s\n", time.Now().Format(time.TimeOnly), msg)
	}
	r := newRig(connectUSB, logf)
	defer r.Close() // disconnects cleanly after a direct command
	return program(r, cfg).Main(ctx, args)
}

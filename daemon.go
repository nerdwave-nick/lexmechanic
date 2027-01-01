package lexmechanic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Daemon makes a Program resident: `lex serve` runs the Program's handlers in
// one long-lived process (which can hold a device connection), and every
// other invocation forwards its arguments over a Unix socket and replays the
// daemon's output and exit status. Help and the lex namespace never forward.
type Daemon struct {
	// Socket is the socket's path. Default: $XDG_RUNTIME_DIR/<name>.sock,
	// or <temp dir>/<name>-<uid>.sock without XDG_RUNTIME_DIR.
	Socket string
	// Direct runs the handlers in the invoking process when no daemon
	// answers, instead of failing.
	Direct bool
	// Run, when set, runs alongside the daemon until ctx ends, e.g. to keep
	// a device connected. If it returns an error, serving stops.
	Run func(ctx context.Context) error
	// DialTimeout bounds connecting to the daemon (default 200ms).
	DialTimeout time.Duration
}

func (d *Daemon) socket(name string) string {
	if d.Socket != "" {
		return d.Socket
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(dir) {
		return filepath.Join(dir, name+".sock")
	}
	return filepath.Join(os.TempDir(), name+"-"+strconv.Itoa(os.Getuid())+".sock")
}

// request and response are the daemon's protocol: one JSON object each way
// per connection.
type request struct {
	Args []string `json:"args"`
}

type response struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
}

// forward sends args to the daemon. ok is false when no daemon answers, so
// the caller may run the command itself.
func (d *Daemon) forward(ctx context.Context, name string, args []string, stdout, stderr io.Writer) (code int, ok bool) {
	timeout := d.DialTimeout
	if timeout == 0 {
		timeout = 200 * time.Millisecond
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "unix", d.socket(name))
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if err := json.NewEncoder(conn).Encode(request{Args: args}); err != nil {
		fmt.Fprintf(stderr, "%s: talking to the daemon: %v\n", name, err)
		return ExitFailed, true
	}
	var resp response
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&resp); err != nil {
		// The request reached the daemon; a change may have happened.
		fmt.Fprintf(stderr, "%s: no answer from the daemon: %v\n", name, err)
		return ExitUnconfirmed, true
	}
	io.WriteString(stdout, resp.Stdout)
	io.WriteString(stderr, resp.Stderr)
	return resp.Code, true
}

// Serve runs the daemon until ctx ends: it listens on the socket, answers
// forwarded commands with the Program's handlers, and runs Daemon.Run
// alongside. A stale socket left by a dead daemon is replaced; a live one
// makes Serve fail.
func (p *Program) Serve(ctx context.Context) error {
	if p.Daemon == nil {
		return errors.New("the program has no daemon")
	}
	if _, err := p.Command(); err != nil {
		return err
	}
	path := p.Daemon.socket(p.Name)
	if conn, err := net.DialTimeout("unix", path, 200*time.Millisecond); err == nil {
		conn.Close()
		return fmt.Errorf("a daemon already answers at %s", path)
	}
	os.Remove(path) // stale
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 1)
	var wg sync.WaitGroup
	if p.Daemon.Run != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.Daemon.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				errs <- err
				cancel()
			}
		}()
	}
	go func() {
		<-ctx.Done()
		listener.Close()
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.answer(ctx, conn)
		}()
	}
	cancel()
	wg.Wait()
	os.Remove(path)
	select {
	case err := <-errs:
		return err
	default:
		return ctx.Err()
	}
}

func (p *Program) answer(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	var req request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}
	var stdout, stderr bytes.Buffer
	code := p.run(ctx, req.Args, &stdout, &stderr, false)
	json.NewEncoder(conn).Encode(response{Stdout: stdout.String(), Stderr: stderr.String(), Code: code})
}

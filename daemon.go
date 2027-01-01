package lexmechanic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Daemon makes a Program resident: `lex serve` runs the Program's handlers in
// one long-lived process (which can hold a device connection), and every
// other invocation forwards its arguments over a Unix socket and replays the
// daemon's output and exit status. Help and the lex namespace never forward.
//
// Only one daemon per socket runs at a time (a lock file next to the socket
// decides), and both ends check that the other runs as the same user.
type Daemon struct {
	// Socket is the socket's path. Default: $XDG_RUNTIME_DIR/<name>.sock,
	// or daemon.sock in a private <temp dir>/<name>-<uid> directory without
	// XDG_RUNTIME_DIR. The default therefore depends on the environment: a
	// cron job or a bare SSH session may look elsewhere than the daemon.
	//
	// A socket set here, or the temporary one, must be in a directory (not a
	// symlink) that this user owns and that is closed to everyone else
	// (mode 0700); it is created if missing. Peer credentials are only
	// checked on Linux; elsewhere the directory is the protection.
	Socket string
	// Direct runs the handlers in the invoking process when no daemon is
	// running, instead of failing. It never applies when a daemon exists but
	// can't be reached.
	Direct bool
	// Run, when set, runs alongside the daemon until ctx ends, e.g. to keep a
	// device connected. If it returns an error, serving stops with it.
	Run func(ctx context.Context) error
	// DialTimeout bounds connecting to the daemon (default 200ms).
	DialTimeout time.Duration
	// RequestTimeout bounds a forwarded command (default 2 minutes).
	// Completion always gets 500ms and then completes locally.
	RequestTimeout time.Duration

	identity string // replaces buildIdentity in tests
}

func (d *Daemon) build() (string, error) {
	if d.identity != "" {
		return d.identity, nil
	}
	return buildIdentity()
}

type inDaemonKey struct{}

// InDaemon reports whether ctx belongs to a running daemon: Daemon.Run's
// context and the context of every command the daemon answers. Handlers use
// it to tell the daemon from a direct invocation.
func InDaemon(ctx context.Context) bool {
	in, _ := ctx.Value(inDaemonKey{}).(bool)
	return in
}

// WithDaemon marks ctx as a daemon's, as Serve does for Daemon.Run and the
// commands it answers. It is for tests and for daemons not run by Serve.
func WithDaemon(ctx context.Context) context.Context {
	return context.WithValue(ctx, inDaemonKey{}, true)
}

func (d *Daemon) socket(name string) string {
	if d.Socket != "" {
		return d.Socket
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(dir) {
		return filepath.Join(dir, name+".sock")
	}
	return filepath.Join(os.TempDir(), name+"-"+strconv.Itoa(os.Getuid()), "daemon.sock")
}

func (d *Daemon) dialTimeout() time.Duration {
	if d.DialTimeout > 0 {
		return d.DialTimeout
	}
	return 200 * time.Millisecond
}

// privateDir makes sure the directory holding the socket exists and that
// only this user can use it: created 0700 if missing; an existing one must be
// a real directory owned by this user and closed to others. The default
// runtime directory is trusted as it is.
func (d *Daemon) privateDir(path string) error {
	dir := filepath.Dir(path)
	if d.Socket == "" && filepath.IsAbs(os.Getenv("XDG_RUNTIME_DIR")) {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if err := ownedPrivately(info); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	return nil
}

// request and response are the daemon's protocol: one JSON object each way
// per connection. The daemon only speaks commands of its own build: another
// one may know other commands, or mean something else by them.
type request struct {
	Build string   `json:"build"`
	Args  []string `json:"args"`
}

type response struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
	// OtherBuild refuses a request from another build; nothing was run.
	OtherBuild bool `json:"other-build,omitempty"`
}

const maxRequest = 1 << 20

type forwardResult int

const (
	answered forwardResult = iota // the daemon answered; use its exit status
	absent                        // no daemon runs (or completion timed out)
	failed                        // a daemon exists but the exchange failed; already reported
)

// forward sends args to the daemon. mayChange says whether the command can
// change something, which decides the exit status when the daemon stops
// answering midway.
func (d *Daemon) forward(ctx context.Context, name string, args []string, stdout, stderr io.Writer, mayChange, completion bool) (int, forwardResult) {
	path := d.socket(name)
	build, err := d.build()
	if err != nil {
		if completion {
			return 0, absent
		}
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return ExitFailed, failed
	}
	dialer := net.Dialer{Timeout: d.dialTimeout()}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return 0, absent
		}
		if completion {
			return 0, absent // never disturb typing: complete locally
		}
		fmt.Fprintf(stderr, "%s: can't reach the daemon at %s: %v\n", name, path, err)
		return ExitFailed, failed
	}
	defer conn.Close()
	if err := samePeer(conn); err != nil {
		if completion {
			return 0, absent
		}
		fmt.Fprintf(stderr, "%s: refusing the daemon at %s: %v\n", name, path, err)
		return ExitFailed, failed
	}
	timeout := d.RequestTimeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	if completion {
		timeout = 500 * time.Millisecond
	}
	conn.SetDeadline(time.Now().Add(timeout))
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	lost := func(what string, err error) (int, forwardResult) {
		if completion {
			return 0, absent // complete locally instead
		}
		fmt.Fprintf(stderr, "%s: %s the daemon: %v\n", name, what, err)
		if mayChange {
			return ExitUnconfirmed, failed // the request may have reached it
		}
		return ExitFailed, failed
	}
	if err := json.NewEncoder(conn).Encode(request{Build: build, Args: args}); err != nil {
		return lost("sending to", err)
	}
	var resp response
	if err := json.NewDecoder(bufio.NewReader(io.LimitReader(conn, 64*maxRequest))).Decode(&resp); err != nil {
		return lost("no answer from", err)
	}
	if resp.OtherBuild {
		if completion {
			return 0, absent
		}
		fmt.Fprintf(stderr, "%s: the running daemon is a different build than this command; restart the daemon ('%s %s serve')\n", name, name, Namespace)
		return ExitFailed, failed
	}
	io.WriteString(stdout, resp.Stdout)
	io.WriteString(stderr, resp.Stderr)
	return resp.Code, answered
}

// Serve runs the daemon until ctx ends: it takes the daemon lock, listens on
// the socket, answers forwarded commands with the Program's handlers, and
// runs Daemon.Run alongside. It returns ctx's error after a requested stop,
// and any other error that ends serving.
func (p *Program) Serve(ctx context.Context) error {
	if p.Daemon == nil {
		return errors.New("the program has no daemon")
	}
	if _, err := p.Command(); err != nil {
		return err
	}
	d := p.Daemon
	build, err := d.build()
	if err != nil {
		return err
	}
	path := d.socket(p.Name)
	if err := d.privateDir(path); err != nil {
		return err
	}
	unlock, err := lockFile(path + ".lock")
	if err != nil {
		return fmt.Errorf("a daemon already runs for %s: %w", path, err)
	}
	defer unlock()
	// Holding the lock, anything at the path is a dead daemon's socket.
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&fs.ModeSocket == 0 {
			return fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return err
	}

	parent := ctx
	ctx, cancel := context.WithCancel(WithDaemon(ctx))
	defer cancel()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		stopErr  error
		conns    = map[net.Conn]struct{}{}
		shutdown bool
	)
	stopWith := func(err error) {
		mu.Lock()
		if stopErr == nil {
			stopErr = err
		}
		mu.Unlock()
		cancel()
	}
	if d.Run != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := d.Run(ctx); err != nil && ctx.Err() == nil {
				stopWith(err)
			}
		}()
	}
	go func() {
		<-ctx.Done()
		listener.Close()
		mu.Lock()
		shutdown = true
		for c := range conns {
			c.Close()
		}
		mu.Unlock()
	}()

	backoff := 5 * time.Millisecond
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			if temporary(err) { // e.g. out of file descriptors
				time.Sleep(backoff)
				backoff = min(2*backoff, time.Second)
				continue
			}
			stopWith(fmt.Errorf("accepting: %w", err))
			break
		}
		backoff = 5 * time.Millisecond
		mu.Lock()
		if shutdown {
			mu.Unlock()
			conn.Close()
			break
		}
		conns[conn] = struct{}{}
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.answer(ctx, conn, build)
			mu.Lock()
			delete(conns, conn)
			mu.Unlock()
		}()
	}
	cancel()
	listener.Close() // unlinks the socket before the lock is released
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if stopErr != nil {
		return stopErr
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	return errors.New("stopped unexpectedly")
}

func temporary(err error) bool {
	return errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) ||
		errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EINTR) || errors.Is(err, syscall.ENOBUFS)
}

func (p *Program) answer(ctx context.Context, conn net.Conn, build string) {
	defer conn.Close()
	if err := samePeer(conn); err != nil {
		return
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req request
	if err := json.NewDecoder(bufio.NewReader(io.LimitReader(conn, maxRequest))).Decode(&req); err != nil {
		return
	}
	conn.SetReadDeadline(time.Time{})
	if req.Build != build {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		json.NewEncoder(conn).Encode(response{OtherBuild: true})
		return
	}
	var stdout, stderr bytes.Buffer
	code := p.runGuarded(ctx, req.Args, &stdout, &stderr)
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	json.NewEncoder(conn).Encode(response{Stdout: stdout.String(), Stderr: stderr.String(), Code: code})
}

// runGuarded runs a command and turns a handler's panic into a failure of
// that command alone, so the daemon keeps serving the others.
func (p *Program) runGuarded(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		fmt.Fprintf(os.Stderr, "%s: panic in %q: %v\n%s", p.Name, args, r, debug.Stack())
		fmt.Fprintf(stderr, "%s: internal error: %v (see the daemon's log)\n", p.Name, r)
		code = ExitFailed
		if root, err := p.Command(); err == nil {
			if parsed, err := root.Parse(args); err == nil && mayChange(parsed) {
				code = ExitUnconfirmed // a change may have happened before the panic
			}
		}
	}()
	return p.run(ctx, args, stdout, stderr, false)
}

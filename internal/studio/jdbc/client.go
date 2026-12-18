// Package jdbc implements the Go side of the optional JDBC bridge. Each
// Client owns one Java bridge process and one JDBC connection, isolating
// tenants and ensuring process crashes or timeouts cannot poison other sessions.
package jdbc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Options describes one JDBC source session. Runtime locations, driver
// directories, driver jars and allowlists are deployment-managed and are not
// part of source options.
type Options struct {
	DriverClass         string
	URL                 string
	User                string
	Password            string
	MaxRows             int
	ReadOnly            bool
	LoginTimeoutSeconds int
	QueryTimeout        time.Duration
}

// Column mirrors metadata returned by the bridge.
type Column struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Primary  bool   `json:"primary"`
}

// Table describes a JDBC table or view.
type Table struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Columns []Column `json:"columns"`
}

// Result is a query response returned by the bridge.
type Result struct {
	Columns     []string `json:"columns"`
	Rows        [][]any  `json:"rows"`
	UpdateCount int64    `json:"updateCount"`
}

type response struct {
	ID          *int64  `json:"id"`
	OK          bool    `json:"ok"`
	Error       string  `json:"error"`
	Columns     []string `json:"columns"`
	Rows        [][]any `json:"rows"`
	UpdateCount int64   `json:"updateCount"`
	Tables      []Table `json:"tables"`
}

type pendingCall struct {
	ch chan response
}

// Client manages the bridge process for one JDBC source.
type Client struct {
	opts Options

	startMu sync.Mutex // serializes process start/open
	proc    *exec.Cmd
	stdin   io.WriteCloser
	pid     int

	writeMu sync.Mutex
	pendMu  sync.Mutex
	pending map[int64]*pendingCall
	nextID  atomic.Int64
	closed  atomic.Bool
	alive   atomic.Bool
}

// New creates a lazy JDBC client. Call Open or Query to start the process.
func New(opts Options) *Client {
	if opts.MaxRows <= 0 || opts.MaxRows > 100000 {
		opts.MaxRows = 10000
	}
	if opts.LoginTimeoutSeconds <= 0 || opts.LoginTimeoutSeconds > 120 {
		opts.LoginTimeoutSeconds = 15
	}
	if opts.QueryTimeout <= 0 {
		opts.QueryTimeout = 15 * time.Second
	}
	return &Client{opts: opts, pending: make(map[int64]*pendingCall)}
}


// Open starts the bridge process and establishes the JDBC connection.
func (c *Client) Open(ctx context.Context) error {
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if c.closed.Load() {
		return errors.New("JDBC client is closed")
	}
	if c.alive.Load() {
		return nil
	}
	return c.startLocked(ctx)
}

// validateDeployment re-reads administrator settings and validates the
// connection before any process is started or request is sent.
func (c *Client) validateDeployment() (Deployment, error) {
	d, err := ResolveDeployment()
	if err != nil {
		return d, err
	}
	if err := d.ValidateForConnection(c.opts.DriverClass, c.opts.URL); err != nil {
		return d, err
	}
	return d, nil
}

func replaceEnv(base []string, values map[string]string) []string {
	out := make([]string, 0, len(base)+len(values))
	for _, entry := range base {
		name := entry
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			name = entry[:idx]
		}
		if _, replaced := values[strings.ToUpper(name)]; replaced {
			continue
		}
		out = append(out, entry)
	}
	for key, value := range values {
		out = append(out, key+"="+value)
	}
	return out
}

func (c *Client) startLocked(ctx context.Context) error {
	deployment, err := c.validateDeployment()
	if err != nil {
		return err
	}
	cmd := exec.Command(deployment.Java, "-cp", deployment.BridgeClasspath, "studio.jdbc.JdbcBridge")
	envValues := map[string]string{
	"TOOLBOX_JDBC_DRIVER_DIR":            deployment.DriverDir,
	"TOOLBOX_JDBC_ALLOWED_DRIVERS":       strings.Join(deployment.AllowedDrivers, ","),
	"TOOLBOX_JDBC_ALLOWED_URL_PREFIXES":  strings.Join(deployment.AllowedTargets, ","),
	"TOOLBOX_JDBC_ALLOWED_URL_OPTIONS":   strings.Join(deployment.AllowedURLOptions, ","),
	"TOOLBOX_JDBC_REDACT_PASSWORD":       c.opts.Password,
	}
	env := os.Environ()
	cmd.Env = replaceEnv(env, envValues)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("JDBC bridge stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("JDBC bridge stdout: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &stderr, limit: 8192}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start JDBC bridge: %w", err)
	}
	c.proc = cmd
	c.stdin = stdin
	c.pid = cmd.Process.Pid
	c.alive.Store(true)
	go c.readLoop(stdout)
	go func(cmd *exec.Cmd, pid int) {
		_ = cmd.Wait()
		c.onProcessExit(pid, stderr.String())
	}(cmd, c.pid)

	openCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err = c.call(openCtx, "open", map[string]any{
		"driverClass":         c.opts.DriverClass,
		"url":                 c.opts.URL,
		"user":                c.opts.User,
		"password":            c.opts.Password,
		"maxRows":             c.opts.MaxRows,
		"readOnly":            c.opts.ReadOnly,
		"loginTimeoutSeconds": c.opts.LoginTimeoutSeconds,
	}, false)
	if err != nil {
		c.killProcess()
		return fmt.Errorf("open JDBC connection: %w", err)
	}
	return nil
}

func (c *Client) readLoop(stdout io.ReadCloser) {
	defer stdout.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var resp response
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.UseNumber()
		if err := dec.Decode(&resp); err != nil {
			continue
		}
		normalizeResponse(&resp)
		if resp.ID != nil {
			c.pendMu.Lock()
			pc := c.pending[*resp.ID]
			delete(c.pending, *resp.ID)
			c.pendMu.Unlock()
			if pc != nil {
				select {
				case pc.ch <- resp:
				default:
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		// Output framing broke (for example an oversized response). Kill the
		// bridge so in-flight calls fail promptly and the next call restarts.
		c.killProcess()
	}
}

func normalizeResponse(resp *response) {
	for i, row := range resp.Rows {
		for j, v := range row {
			if n, ok := v.(json.Number); ok {
				resp.Rows[i][j] = normalizeNumber(n)
			}
		}
	}
}

func normalizeNumber(n json.Number) any {
	s := n.String()
	if strings.ContainsAny(s, ".eE") {
		if f, err := n.Float64(); err == nil {
			return f
		}
		return s
	}
	if i, err := n.Int64(); err == nil {
		return i
	}
	return s
}

func (c *Client) onProcessExit(pid int, stderr string) {
	c.pendMu.Lock()
	current := c.pid == pid
	if current {
		c.alive.Store(false)
		c.proc = nil
		c.stdin = nil
	}
	var toFail []*pendingCall
	if current {
		for id, pc := range c.pending {
			toFail = append(toFail, pc)
			delete(c.pending, id)
		}
	}
	c.pendMu.Unlock()
	msg := "JDBC bridge process exited"
	if strings.TrimSpace(stderr) != "" {
		msg += ": " + truncate(redactStderr(stderr), 400)
	}
	for _, pc := range toFail {
		select {
		case pc.ch <- response{OK: false, Error: msg}:
		default:
		}
	}
}

func redactStderr(text string) string {
	// Avoid surfacing potentially sensitive environment details in errors.
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return strings.Join(lines, " ")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func (c *Client) call(ctx context.Context, op string, payload map[string]any, resetOnCancel bool) (response, error) {
	if c.closed.Load() {
		return response{}, errors.New("JDBC client is closed")
	}
	if !c.alive.Load() {
		return response{}, errors.New("JDBC bridge is not connected")
	}
	id := c.nextID.Add(1)
	req := map[string]any{"id": id, "op": op}
	for k, v := range payload {
		req[k] = v
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		return response{}, err
	}
	pc := &pendingCall{ch: make(chan response, 1)}
	c.pendMu.Lock()
	if !c.alive.Load() {
		c.pendMu.Unlock()
		return response{}, errors.New("JDBC bridge is not connected")
	}
	c.pending[id] = pc
	c.pendMu.Unlock()

	c.writeMu.Lock()
	stdin := c.stdin
	var writeErr error
	if stdin == nil {
		writeErr = errors.New("JDBC bridge stdin is closed")
	} else {
		_, writeErr = stdin.Write(append(encoded, '\n'))
	}
	c.writeMu.Unlock()
	if writeErr != nil {
		c.removePending(id)
		return response{}, fmt.Errorf("write JDBC bridge request: %w", redactErr(writeErr, c.opts.Password))
	}

	select {
	case resp := <-pc.ch:
		if !resp.OK {
			return resp, errors.New(redactSecret(resp.Error, c.opts.Password))
		}
		return resp, nil
	case <-ctx.Done():
		c.removePending(id)
		// Ask the bridge to cancel the running statement, then tear down the
		// process so a stuck driver cannot retain the worker or connection.
		c.sendNoWait(map[string]any{"id": c.nextID.Add(1), "op": "cancel", "targetId": id})
		if resetOnCancel {
			go c.killProcess()
		}
		return response{}, ctx.Err()
	}
}

func (c *Client) removePending(id int64) {
	c.pendMu.Lock()
	delete(c.pending, id)
	c.pendMu.Unlock()
}

func (c *Client) sendNoWait(payload map[string]any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.stdin != nil {
		_, _ = c.stdin.Write(append(encoded, '\n'))
	}
}

func (c *Client) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); !ok && c.opts.QueryTimeout > 0 {
		return context.WithTimeout(ctx, c.opts.QueryTimeout)
	}
	return ctx, func() {}
}

// Query executes a parameterized statement and returns columns and rows. If the
// bridge process died before the request, it is restarted and the query is
// retried once so transient process failures recover automatically.
func (c *Client) Query(ctx context.Context, sql string, params []any) (Result, error) {
	callCtx, cancel := c.callContext(ctx)
	defer cancel()
	if _, err := c.validateDeployment(); err != nil {
		return Result{}, err
	}
	if err := c.ensureOpen(callCtx); err != nil {
		return Result{}, err
	}
	if params == nil {
		params = []any{}
	}
	timeoutSec := int(c.opts.QueryTimeout / time.Second)
	if timeoutSec <= 0 {
		timeoutSec = 15
	}
	payload := map[string]any{
		"sql":            sql,
		"params":         params,
		"timeoutSeconds": timeoutSec,
	}
	resp, err := c.call(callCtx, "query", payload, true)
	if err != nil && callCtx.Err() == nil && (!c.alive.Load() || strings.Contains(err.Error(), "process exited") || strings.Contains(err.Error(), "write JDBC bridge")) {
		if reopenErr := c.ensureOpen(callCtx); reopenErr == nil {
			resp, err = c.call(callCtx, "query", payload, true)
		}
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Columns: resp.Columns, Rows: resp.Rows, UpdateCount: resp.UpdateCount}, nil
}

// ProcessID returns the current bridge process PID, or 0 when not running.
// It is useful for diagnostics and failure-recovery tests.
func (c *Client) ProcessID() int {
	c.pendMu.Lock()
	defer c.pendMu.Unlock()
	if !c.alive.Load() {
		return 0
	}
	return c.pid
}

// Schema reads tables, views and columns using JDBC DatabaseMetaData.
func (c *Client) Schema(ctx context.Context) ([]Table, error) {
	callCtx, cancel := c.callContext(ctx)
	defer cancel()
	if _, err := c.validateDeployment(); err != nil {
		return nil, err
	}
	if err := c.ensureOpen(callCtx); err != nil {
		return nil, err
	}
	resp, err := c.call(callCtx, "schema", nil, true)
	if err != nil {
		return nil, err
	}
	return resp.Tables, nil
}

func (c *Client) ensureOpen(ctx context.Context) error {
	if c.alive.Load() {
		return nil
	}
	if _, err := c.validateDeployment(); err != nil {
		return err
	}
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if c.closed.Load() {
		return errors.New("JDBC client is closed")
	}
	if c.alive.Load() {
		return nil
	}
	return c.startLocked(ctx)
}

func (c *Client) killProcess() {
	c.pendMu.Lock()
	proc := c.proc
	stdin := c.stdin
	if c.proc != nil {
		c.alive.Store(false)
	}
	c.pendMu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if proc != nil && proc.Process != nil {
		_ = proc.Process.Kill()
	}
}

// Close shuts down the bridge process and releases the JDBC connection.
func (c *Client) Close() error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	if c.alive.Load() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = c.call(ctx, "close", nil, false)
		cancel()
		// Give embedded drivers (e.g. H2 file stores) a short grace period to
		// finish flushing and let the JVM exit naturally before force-killing.
		deadline := time.Now().Add(500 * time.Millisecond)
		for c.alive.Load() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	c.killProcess()
	return nil
}

func redactSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "********")
}

func redactErr(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), secret, "********")
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

type limitedWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	original := len(p)
	remaining := w.limit - w.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			w.buf.Write(p[:remaining])
		} else {
			w.buf.Write(p)
		}
	}
	return original, nil
}

// Available reports whether the deployment-managed bridge and Java can be
// located and allowlists configured.
func Available() (bool, string) {
	if _, err := ResolveDeployment(); err != nil {
		return false, err.Error()
	}
	return true, ""
}

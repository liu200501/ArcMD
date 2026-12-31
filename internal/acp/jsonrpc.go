// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors
//
// Package acp implements a pure-Go Agent Client Protocol (ACP) client, process
// launcher, model/capability discovery, loopback MCP tool host, and persistent
// session manager without CGO or external runtime dependencies.
package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// ProtocolVersion is ACP protocol version 1.
const ProtocolVersion = 1

// Outbound Agent JSON-RPC methods.
const (
	MethodInitialize             = "initialize"
	MethodAuthenticate           = "authenticate"
	MethodSessionNew             = "session/new"
	MethodSessionLoad            = "session/load"
	MethodSessionResume          = "session/resume"
	MethodSessionClose           = "session/close"
	MethodSessionPrompt          = "session/prompt"
	MethodSessionCancel          = "session/cancel"
	MethodSessionSetMode         = "session/set_mode"
	MethodSessionSetModel        = "session/set_model"
	MethodSessionSetConfigOption = "session/set_config_option"
)

// Inbound Client JSON-RPC methods & notifications.
const (
	MethodSessionUpdate            = "session/update"
	MethodSessionRequestPermission = "session/request_permission"
	MethodFSReadTextFile           = "fs/read_text_file"
	MethodFSWriteTextFile          = "fs/write_text_file"
	MethodTerminalCreate           = "terminal/create"
	MethodTerminalOutput           = "terminal/output"
	MethodTerminalRelease          = "terminal/release"
	MethodTerminalWaitForExit      = "terminal/wait_for_exit"
	MethodTerminalKill             = "terminal/kill"
	MethodElicitationCreate        = "elicitation/create"
	MethodElicitationComplete      = "elicitation/complete"
)

// ErrConnectionClosed is returned when the ACP stdio stream closes while a
// request is awaiting a response.
var ErrConnectionClosed = errors.New("ACP connection closed")

// RequestError represents a JSON-RPC 2.0 error object.
type RequestError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RequestError) Error() string { return e.Detail() }

// Detail extracts nested details or messages from Data when present so generic
// "-32603 Internal error" responses remain actionable.
func (e *RequestError) Detail() string {
	if e == nil {
		return ""
	}
	if len(e.Data) == 0 {
		return e.Message
	}
	var s string
	if json.Unmarshal(e.Data, &s) == nil && s != "" && s != e.Message {
		return e.Message + ": " + s
	}
	var m map[string]any
	if json.Unmarshal(e.Data, &m) == nil {
		detail, _ := m["details"].(string)
		if detail == "" {
			detail, _ = m["message"].(string)
		}
		if detail != "" && detail != e.Message {
			return e.Message + ": " + detail
		}
	}
	return e.Message
}

// MethodNotFound returns a standard JSON-RPC -32601 error.
func MethodNotFound(method string) *RequestError {
	raw, _ := json.Marshal(map[string]string{"method": method})
	return &RequestError{Code: -32601, Message: "Method not found: " + method, Data: raw}
}

// InternalError returns a standard JSON-RPC -32603 error.
func InternalError(msg string) *RequestError {
	raw, _ := json.Marshal(map[string]string{"details": msg})
	return &RequestError{Code: -32603, Message: "Internal error", Data: raw}
}

// RequestHandler answers an inbound request from the ACP agent.
type RequestHandler func(ctx context.Context, method string, params json.RawMessage) (any, error)

// NotificationHandler processes an inbound notification from the ACP agent.
type NotificationHandler func(ctx context.Context, method string, params json.RawMessage) error

type rpcResult struct {
	raw json.RawMessage
	err error
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RequestError   `json:"error,omitempty"`
}

// Connection manages newline-delimited JSON-RPC 2.0 communication over stdio.
type Connection struct {
	w          io.Writer
	wmu        sync.Mutex
	mu         sync.Mutex
	nextID     int64
	pending    map[string]chan rpcResult
	requestCtx context.Context
	inflight   chan struct{}
	onReq      RequestHandler
	onNote     NotificationHandler
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
}

// NewConnection starts reading newline-delimited JSON-RPC 2.0 frames from r
// and sends outbound messages to w.
func NewConnection(r io.Reader, w io.Writer, onReq RequestHandler, onNote NotificationHandler) *Connection {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Connection{
		w:        w,
		pending:  make(map[string]chan rpcResult),
		inflight: make(chan struct{}, 64),
		onReq:    onReq,
		onNote:   onNote,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
	}
	go c.readLoop(r)
	return c
}

// Done closes when the inbound reader terminates.
func (c *Connection) Done() <-chan struct{} { return c.done }

// Close cancels the connection context; closing the underlying pipe finishes readLoop.
func (c *Connection) Close() { c.cancel() }

func normalizeRPCID(raw json.RawMessage) string {
	return strings.TrimSpace(string(raw))
}

func (c *Connection) readLoop(r io.Reader) {
	defer func() {
		c.cancel()
		c.mu.Lock()
		pending := c.pending
		c.pending = make(map[string]chan rpcResult)
		c.mu.Unlock()
		for _, ch := range pending {
			ch <- rpcResult{err: ErrConnectionClosed}
		}
		close(c.done)
	}()

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	for scanner.Scan() {
		var env rpcEnvelope
		if json.Unmarshal(scanner.Bytes(), &env) != nil {
			continue
		}
		c.dispatch(env)
		if c.ctx.Err() != nil {
			return
		}
	}
}

// Capture the active turn before dispatching asynchronous callbacks.
func (c *Connection) setRequestContext(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requestCtx = ctx
}

func (c *Connection) dispatch(env rpcEnvelope) {
	hasMethod := env.Method != ""
	hasID := len(bytes.TrimSpace(env.ID)) > 0 && string(bytes.TrimSpace(env.ID)) != "null"

	switch {
	case hasMethod && hasID:
		c.mu.Lock()
		ctx := c.requestCtx
		c.mu.Unlock()
		if ctx == nil {
			ctx = c.ctx
		}
		select {
		case c.inflight <- struct{}{}:
		default:
			// Do not block the read loop behind an approval waiting for user input.
			c.cancel()
			return
		}
		go func() {
			defer func() { <-c.inflight }()
			res, rerr := c.invokeRequest(ctx, env.Method, env.Params)
			out := map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
			}
			if rerr != nil {
				out["error"] = rerr
			} else {
				out["result"] = res
			}
			_ = c.writeJSON(c.ctx, out)
		}()
	case hasMethod:
		if c.onNote != nil {
			_ = c.invokeNotification(env.Method, env.Params)
		}
	case hasID:
		key := normalizeRPCID(env.ID)
		c.mu.Lock()
		ch, ok := c.pending[key]
		if ok {
			delete(c.pending, key)
		}
		c.mu.Unlock()
		if ok {
			if env.Error != nil {
				ch <- rpcResult{err: env.Error}
			} else {
				ch <- rpcResult{raw: env.Result}
			}
		}
	}
}

func (c *Connection) invokeRequest(ctx context.Context, method string, params json.RawMessage) (res any, rerr *RequestError) {
	defer func() {
		if p := recover(); p != nil {
			rerr = InternalError(fmt.Sprint(p))
		}
	}()
	if c.onReq == nil {
		return nil, MethodNotFound(method)
	}
	v, err := c.onReq(ctx, method, params)
	if err != nil {
		var re *RequestError
		if errors.As(err, &re) {
			return nil, re
		}
		return nil, InternalError(err.Error())
	}
	return v, nil
}

func (c *Connection) invokeNotification(method string, params json.RawMessage) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return c.onNote(c.ctx, method, params)
}

func (c *Connection) writeJSON(ctx context.Context, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = c.w.Write(b)
	return err
}

// SendNotification writes a JSON-RPC 2.0 notification without an id.
func (c *Connection) SendNotification(method string, params any) error {
	msg := map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
	}
	if params != nil {
		msg["params"] = params
	}
	return c.writeJSON(c.ctx, msg)
}

// SendRequest sends a JSON-RPC 2.0 request and decodes the result into dst
// (when dst is non-nil).
func (c *Connection) SendRequest(ctx context.Context, method string, params any, dst any) error {
	select {
	case <-c.done:
		return ErrConnectionClosed
	default:
	}

	c.mu.Lock()
	id := c.nextID
	c.nextID++
	key := fmt.Sprintf("%d", id)
	ch := make(chan rpcResult, 1)
	c.pending[key] = ch
	c.mu.Unlock()

	cleanup := func() {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
	}

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}
	// A stopped agent can stop consuming stdin. Let cancellation and startup
	// deadlines reach the owner, which closes the pipes on teardown.
	written := make(chan error, 1)
	go func() { written <- c.writeJSON(ctx, req) }()
	select {
	case err := <-written:
		if err != nil {
			cleanup()
			return err
		}
	case <-ctx.Done():
		cleanup()
		return ctx.Err()
	case <-c.ctx.Done():
		cleanup()
		return ErrConnectionClosed
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if dst != nil && len(res.raw) > 0 && string(bytes.TrimSpace(res.raw)) != "null" {
			return json.Unmarshal(res.raw, dst)
		}
		return nil
	case <-ctx.Done():
		cleanup()
		return ctx.Err()
	case <-c.done:
		cleanup()
		return ErrConnectionClosed
	}
}

// ClientCallbacks handles agent-initiated callbacks on an ACP session.
type ClientCallbacks struct {
	OnSessionUpdate     func(ctx context.Context, params json.RawMessage) error
	OnRequestPermission func(ctx context.Context, params json.RawMessage) (any, error)
	OnElicitation       func(ctx context.Context, params json.RawMessage) (any, error)
}

// Client wraps Connection with typed ACP client methods.
type Client struct {
	Conn *Connection
}

// NewClient constructs an ACP client over r (agent stdout) and w (agent stdin).
func NewClient(r io.Reader, w io.Writer, cb ClientCallbacks) *Client {
	onReq := func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case MethodSessionRequestPermission:
			if cb.OnRequestPermission != nil {
				return cb.OnRequestPermission(ctx, params)
			}
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		case MethodElicitationCreate:
			if cb.OnElicitation != nil {
				return cb.OnElicitation(ctx, params)
			}
			return map[string]any{"action": "decline"}, nil
		case MethodTerminalRelease, MethodTerminalKill:
			return map[string]any{}, nil
		default:
			return nil, MethodNotFound(method)
		}
	}
	onNote := func(ctx context.Context, method string, params json.RawMessage) error {
		if method == MethodSessionUpdate && cb.OnSessionUpdate != nil {
			return cb.OnSessionUpdate(ctx, params)
		}
		return nil
	}
	return &Client{Conn: NewConnection(r, w, onReq, onNote)}
}

// Initialize performs the ACP initialize handshake. By default fs and terminal
// client capabilities are omitted so agents prefer the injected arcmd MCP tools.
func (c *Client) Initialize(ctx context.Context) (map[string]any, error) {
	params := map[string]any{
		"protocolVersion":    ProtocolVersion,
		"clientCapabilities": map[string]any{},
		"clientInfo": map[string]any{
			"name":    "ArcMD",
			"version": "1.0.0",
		},
	}
	var out map[string]any
	if err := c.Conn.SendRequest(ctx, MethodInitialize, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Authenticate sends an ACP authenticate call for the specified method ID.
func (c *Client) Authenticate(ctx context.Context, methodID string) error {
	return c.Conn.SendRequest(ctx, MethodAuthenticate, map[string]any{"methodId": methodID}, nil)
}

// NewSession calls session/new.
func (c *Client) NewSession(ctx context.Context, params map[string]any) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.Conn.SendRequest(ctx, MethodSessionNew, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// ResumeSession calls session/resume.
func (c *Client) ResumeSession(ctx context.Context, params map[string]any) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.Conn.SendRequest(ctx, MethodSessionResume, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// LoadSession calls session/load.
func (c *Client) LoadSession(ctx context.Context, params map[string]any) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.Conn.SendRequest(ctx, MethodSessionLoad, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// CloseSession calls session/close.
func (c *Client) CloseSession(ctx context.Context, sessionID string) error {
	return c.Conn.SendRequest(ctx, MethodSessionClose, map[string]any{"sessionId": sessionID}, nil)
}

// SetConfigOption calls session/set_config_option.
func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID string, value any) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.Conn.SendRequest(ctx, MethodSessionSetConfigOption, map[string]any{
		"sessionId": sessionID,
		"configId":  configID,
		"value":     value,
	}, &raw)
	return raw, err
}

// SetModel calls legacy session/set_model.
func (c *Client) SetModel(ctx context.Context, sessionID, modelID string) error {
	return c.Conn.SendRequest(ctx, MethodSessionSetModel, map[string]any{
		"sessionId": sessionID,
		"modelId":   modelID,
	}, nil)
}

// Prompt calls session/prompt and blocks until the turn finishes.
func (c *Client) Prompt(ctx context.Context, sessionID string, contentBlocks []any) (map[string]any, error) {
	var out map[string]any
	err := c.Conn.SendRequest(ctx, MethodSessionPrompt, map[string]any{
		"sessionId": sessionID,
		"prompt":    contentBlocks,
	}, &out)
	return out, err
}

// Cancel sends a session/cancel notification to abort an in-flight prompt.
func (c *Client) Cancel(sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return c.Conn.SendNotification(MethodSessionCancel, map[string]any{"sessionId": sessionID})
}

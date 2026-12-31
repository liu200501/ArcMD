// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
)

// Environment variable names passed to `arcmd mcp` so it bridges stdio directly
// to the in-process ToolProxyHost without requiring Node.js.
const (
	EnvMCPProxyAddr  = "ARCMD_ACP_MCP_ADDR"
	EnvMCPProxyToken = "ARCMD_ACP_MCP_TOKEN"
)

// ToolProxyHost exposes a dynamic slice of []agent.Tool (such as SpaceTools in
// ModeAsk or AssistantTools in ModeAssistant) over a token-authenticated
// 127.0.0.1 loopback socket speaking standard MCP JSON-RPC 2.0.
type ToolProxyHost struct {
	mu       sync.Mutex
	specs    []agent.ToolSpec
	binding  *toolBinding
	inflight chan struct{}
	ln       net.Listener
	addr     string
	token    string
	conns    map[net.Conn]*sync.Mutex
}

// Capture the immutable binding at dispatch so queued requests cannot pick up
// the next turn's tools, permissions or document buffers.
type toolBinding struct {
	ctx   context.Context
	stop  context.CancelFunc
	byKey map[string]agent.Tool
}

const (
	maxProxyConnections = 32
	maxProxyRequests    = 32
	maxProxyFrame       = 4 << 20
	proxyTimeout        = 5 * time.Second
)

// NewToolProxyHost creates an unstarted loopback MCP tool proxy host.
func NewToolProxyHost(initial []agent.Tool) (*ToolProxyHost, error) {
	var rawTok [32]byte
	if _, err := rand.Read(rawTok[:]); err != nil {
		return nil, err
	}
	h := &ToolProxyHost{
		token:    hex.EncodeToString(rawTok[:]),
		inflight: make(chan struct{}, maxProxyRequests),
		conns:    make(map[net.Conn]*sync.Mutex),
	}
	h.SetTools(initial)
	return h, nil
}

// Start begins listening on 127.0.0.1:0 if not already started, and returns the
// loopback address ("127.0.0.1:<port>") and bearer token.
func (h *ToolProxyHost) Start() (addr, token string, err error) {
	h.mu.Lock()
	if h.ln != nil {
		addr, token := h.addr, h.token
		h.mu.Unlock()
		return addr, token, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		h.mu.Unlock()
		return "", "", err
	}
	h.ln = ln
	h.addr = ln.Addr().String()
	addr, token = h.addr, h.token
	h.mu.Unlock()

	go h.acceptLoop(ln)
	return addr, token, nil
}

// MCPServerEntry builds the ACP `session/new` `mcpServers` item launching
// `<binCmd> mcp` connected to this ToolProxyHost.
func (h *ToolProxyHost) MCPServerEntry(name, binCmd string, extraEnv map[string]string) (map[string]any, error) {
	addr, token, err := h.Start()
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "arcmd"
	}
	if binCmd == "" {
		binCmd = "arcmd"
	}
	envItems := []any{
		map[string]any{"name": EnvMCPProxyAddr, "value": addr},
		map[string]any{"name": EnvMCPProxyToken, "value": token},
	}
	for k, v := range extraEnv {
		if k == "" || k == EnvMCPProxyAddr || k == EnvMCPProxyToken {
			continue
		}
		envItems = append(envItems, map[string]any{"name": k, "value": v})
	}
	return map[string]any{
		"name":    name,
		"command": binCmd,
		"args":    []string{"mcp"},
		"env":     envItems,
	}, nil
}

// SetTools hot-swaps the active turn's tools (for example when switching
// between ModeAsk and ModeAssistant or binding a new qaTurn approval bridge)
// and notifies any connected MCP client that the tool list changed.
func (h *ToolProxyHost) SetTools(tools []agent.Tool) {
	h.setTools(context.Background(), tools)
}

// A nil parent advertises the schema during session initialization without
// granting access to any tool runners.
func (h *ToolProxyHost) setTools(parent context.Context, tools []agent.Tool) {
	specs := make([]agent.ToolSpec, len(tools))
	var b *toolBinding
	if parent != nil {
		ctx, cancel := context.WithCancel(parent)
		b = &toolBinding{ctx: ctx, stop: cancel, byKey: make(map[string]agent.Tool, len(tools))}
	}
	for i, t := range tools {
		specs[i] = t.Spec
		if b != nil {
			b.byKey[t.Spec.Name] = t
		}
	}
	h.mu.Lock()
	h.revokeLocked()
	h.specs, h.binding = specs, b
	type connEntry struct {
		c   net.Conn
		wmu *sync.Mutex
	}
	var active []connEntry
	for c, wmu := range h.conns {
		if wmu != nil {
			active = append(active, connEntry{c: c, wmu: wmu})
		}
	}
	h.mu.Unlock()

	if len(active) > 0 {
		note, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"method":  "notifications/tools/list_changed",
		})
		note = append(note, '\n')
		for _, entry := range active {
			go writeProxyFrame(entry.c, entry.wmu, note)
		}
	}
}

func writeProxyFrame(c net.Conn, mu *sync.Mutex, raw []byte) {
	mu.Lock()
	defer mu.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(proxyTimeout))
	if _, err := c.Write(raw); err != nil {
		_ = c.Close()
	}
}

func (h *ToolProxyHost) revokeLocked() {
	if h.binding != nil {
		h.binding.stop()
		h.binding = nil
	}
}

func (h *ToolProxyHost) revoke() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.revokeLocked()
}

// Close stops the listener and disconnects all active MCP proxy sockets.
func (h *ToolProxyHost) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.revokeLocked()
	if h.ln != nil {
		_ = h.ln.Close()
		h.ln = nil
	}
	for c := range h.conns {
		_ = c.Close()
	}
	h.conns = make(map[net.Conn]*sync.Mutex)
	h.addr = ""
}

func (h *ToolProxyHost) acceptLoop(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		h.mu.Lock()
		if h.ln != ln || len(h.conns) >= maxProxyConnections {
			h.mu.Unlock()
			_ = c.Close()
			continue
		}
		h.conns[c] = nil // Track even while waiting for authentication.
		h.mu.Unlock()
		go h.serveConn(c)
	}
}

type proxyHandshake struct {
	Token string `json:"arcmdToken"`
}

func (h *ToolProxyHost) serveConn(c net.Conn) {
	wmu := &sync.Mutex{}
	defer func() {
		h.mu.Lock()
		delete(h.conns, c)
		h.mu.Unlock()
		_ = c.Close()
	}()

	_ = c.SetReadDeadline(time.Now().Add(proxyTimeout))
	br := bufio.NewReaderSize(c, 4096)
	firstLine, err := br.ReadSlice('\n')
	if err != nil {
		return
	}
	var hs proxyHandshake
	if json.Unmarshal(bytes.TrimSpace(firstLine), &hs) != nil {
		return
	}
	if subtle.ConstantTimeCompare([]byte(hs.Token), []byte(h.token)) != 1 {
		return
	}

	_ = c.SetReadDeadline(time.Time{})
	h.mu.Lock()
	if _, tracked := h.conns[c]; !tracked {
		h.mu.Unlock()
		return
	}
	h.conns[c] = wmu
	h.mu.Unlock()

	send := func(msg any) {
		raw, err := json.Marshal(msg)
		if err != nil {
			return
		}
		raw = append(raw, '\n')
		writeProxyFrame(c, wmu, raw)
	}

	// arcmd mcp half-closes its write side on stdin EOF. Finish sending any
	// replies already in progress before closing the socket.
	var replies sync.WaitGroup
	defer replies.Wait()
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 64<<10), maxProxyFrame)
	for scanner.Scan() {
		trimmed := bytes.TrimSpace(scanner.Bytes())
		if len(trimmed) == 0 {
			continue
		}
		var req rpcEnvelope
		if json.Unmarshal(trimmed, &req) != nil {
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      nil,
				"error":   map[string]any{"code": -32700, "message": "parse error"},
			})
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		select {
		case h.inflight <- struct{}{}:
		default:
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": "too many pending requests"}})
			continue
		}
		h.mu.Lock()
		binding := h.binding
		h.mu.Unlock()
		replies.Go(func() {
			defer func() { <-h.inflight }()
			send(h.handleMCPRequest(binding, req.ID, req.Method, req.Params))
		})
	}
}

func (h *ToolProxyHost) handleMCPRequest(binding *toolBinding, id json.RawMessage, method string, params json.RawMessage) map[string]any {
	reply := func(res any) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": id, "result": res}
	}
	fail := func(code int, msg string) map[string]any {
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"error":   map[string]any{"code": code, "message": msg},
		}
	}

	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		pv := "2024-11-05"
		if p.ProtocolVersion == "2025-03-26" {
			pv = p.ProtocolVersion
		}
		return reply(map[string]any{
			"protocolVersion": pv,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": true},
			},
			"serverInfo": map[string]any{
				"name":    "arcmd",
				"version": "1.0.0",
			},
		})
	case "ping":
		return reply(map[string]any{})
	case "tools/list":
		h.mu.Lock()
		specs := h.specs
		h.mu.Unlock()
		wireTools := make([]map[string]any, 0, len(specs))
		for _, spec := range specs {
			var schema any = map[string]any{"type": "object", "properties": map[string]any{}}
			if len(spec.Parameters) > 0 {
				_ = json.Unmarshal(spec.Parameters, &schema)
			}
			desc := spec.Description
			if desc == "" {
				desc = "ArcMD space tool: " + spec.Name
			}
			wireTools = append(wireTools, map[string]any{
				"name":        spec.Name,
				"description": desc,
				"inputSchema": schema,
			})
		}
		return reply(map[string]any{"tools": wireTools})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
			return fail(-32602, "invalid tool call params")
		}
		if binding == nil || binding.ctx.Err() != nil {
			return fail(-32000, "no active ACP turn")
		}
		ctx := binding.ctx
		tool, ok := binding.byKey[p.Name]
		if !ok {
			return reply(map[string]any{
				"isError": true,
				"content": []any{map[string]any{"type": "text", "text": fmt.Sprintf("tool %q is not available in the current mode", p.Name)}},
			})
		}
		args := p.Arguments
		if len(bytes.TrimSpace(args)) == 0 {
			args = json.RawMessage(`{}`)
		}
		if tool.RunResult != nil {
			res, err := tool.RunResult(ctx, args)
			if ctx.Err() != nil {
				return fail(-32000, "ACP turn ended")
			}
			if err != nil {
				return reply(map[string]any{
					"isError": true,
					"content": []any{map[string]any{"type": "text", "text": err.Error()}},
				})
			}
			var content []any
			if res.Text != "" {
				content = append(content, map[string]any{"type": "text", "text": res.Text})
			}
			for _, img := range res.Images {
				mime := img.MIMEType
				if mime == "" {
					mime = "image/png"
				}
				content = append(content, map[string]any{
					"type":     "image",
					"mimeType": mime,
					"data":     base64.StdEncoding.EncodeToString(img.Data),
				})
			}
			if len(content) == 0 {
				content = []any{map[string]any{"type": "text", "text": "ok"}}
			}
			return reply(map[string]any{"content": content})
		}
		if tool.Run == nil {
			return fail(-32603, "tool has no runner")
		}
		text, err := tool.Run(ctx, args)
		if ctx.Err() != nil {
			return fail(-32000, "ACP turn ended")
		}
		if err != nil {
			return reply(map[string]any{
				"isError": true,
				"content": []any{map[string]any{"type": "text", "text": err.Error()}},
			})
		}
		return reply(map[string]any{
			"content": []any{map[string]any{"type": "text", "text": text}},
		})
	default:
		return fail(-32601, "method not found: "+method)
	}
}

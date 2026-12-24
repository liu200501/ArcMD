package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const (
	// anthropicAPIVersion is sent in the anthropic-version header for Messages
	// and Models requests. Using 2023-06-01 keeps compatibility with both
	// Anthropic's API and third-party Anthropic-compatible gateways.
	anthropicAPIVersion = "2023-06-01"

	// anthropicDefaultMaxTokens is the required max_tokens value on Messages
	// requests; streaming avoids HTTP timeouts while giving plenty of room.
	anthropicDefaultMaxTokens = 16384
)

// Anthropic is a service speaking Anthropic's Messages API format:
// POST {BaseURL}/messages (or /v1/messages when BaseURL omits /v1), with the
// reply streamed as server-sent events.
type Anthropic struct {
	// BaseURL is the service's API root, as "https://api.anthropic.com/v1".
	BaseURL string
	Model   string
	APIKey  string
	Client  *http.Client
	// Session is the conversation's ID, sent as x-opencode-session when set.
	Session string
	// MaxTokens overrides anthropicDefaultMaxTokens when positive.
	MaxTokens int
}

// anthropicReplay retains ordered wire content blocks (including thinking and
// redacted_thinking blocks with their signatures) for stateless multi-turn
// Messages tool loops against the same endpoint and model.
type anthropicReplay struct {
	base, model string
	blocks      []json.RawMessage
}

func (r *anthropicReplay) matches(a *Anthropic) bool {
	return a != nil && r != nil && r.model == a.Model &&
		strings.TrimRight(strings.TrimSpace(r.base), "/") == strings.TrimRight(strings.TrimSpace(a.BaseURL), "/")
}

type anthropicCacheControl struct {
	Type string `json:"type"`
}

type anthropicSystemBlock struct {
	Type         string                 `json:"type"`
	Text         string                 `json:"text"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type anthropicTool struct {
	Name         string                 `json:"name"`
	Description  string                 `json:"description,omitempty"`
	InputSchema  json.RawMessage        `json:"input_schema"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicRequest struct {
	Model     string                 `json:"model"`
	MaxTokens int                    `json:"max_tokens"`
	System    []anthropicSystemBlock `json:"system,omitempty"`
	Messages  []anthropicMessage     `json:"messages"`
	Tools     []anthropicTool        `json:"tools,omitempty"`
	Stream    bool                   `json:"stream"`
}

func anthropicEndpoint(baseURL, resource string) string {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return baseURL // Let http.NewRequestWithContext report the invalid URL.
	}
	path := strings.TrimRight(base.EscapedPath(), "/")
	switch {
	case strings.HasSuffix(path, "/messages"), strings.HasSuffix(path, "/models"):
		// A full endpoint fixes the API root, including any gateway prefix.
		return base.JoinPath("..", resource).String()
	case strings.HasSuffix(path, "/v1"), strings.Contains(path, "/v1/"):
		return base.JoinPath(resource).String()
	default:
		return base.JoinPath("v1", resource).String()
	}
}

func anthropicImageBlock(img Image) map[string]any {
	mime := strings.TrimSpace(img.MIMEType)
	if mime == "" {
		mime = "image/png"
	}
	return map[string]any{
		"type": "image",
		"source": anthropicImageSource{
			Type:      "base64",
			MediaType: mime,
			Data:      base64.StdEncoding.EncodeToString(img.Data),
		},
	}
}

func anthropicUserBlocks(msgText string, images []Image) []any {
	blocks := make([]any, 0, 1+len(images))
	for _, img := range images {
		if len(img.Data) == 0 {
			continue
		}
		blocks = append(blocks, anthropicImageBlock(img))
	}
	if msgText != "" || len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": msgText})
	}
	return blocks
}

func anthropicToolResultBlock(m Message) map[string]any {
	block := map[string]any{
		"type":        "tool_result",
		"tool_use_id": m.CallID,
	}
	if m.IsError {
		block["is_error"] = true
	}
	var content []any
	for _, img := range m.Images {
		if len(img.Data) == 0 {
			continue
		}
		content = append(content, anthropicImageBlock(img))
	}
	if len(content) > 0 {
		if m.Text != "" {
			content = append([]any{map[string]any{"type": "text", "text": m.Text}}, content...)
		}
		block["content"] = content
	} else {
		block["content"] = m.Text
	}
	return block
}

func anthropicToolInput(raw string) json.RawMessage {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return json.RawMessage("{}")
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && obj != nil {
		return json.RawMessage(trimmed)
	}
	return json.RawMessage("{}")
}

func anthropicToolSchema(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return json.RawMessage(`{"type":"object"}`)
	}
	return trimmed
}

// body converts the provider-neutral request into Anthropic Messages format.
// Consecutive tool results are merged into a single user message and adjacent
// same-role messages are coalesced to satisfy Anthropic's strict role alternation.
func (a *Anthropic) body(req Request) anthropicRequest {
	maxTokens := a.MaxTokens
	if maxTokens <= 0 {
		maxTokens = anthropicDefaultMaxTokens
	}
	out := anthropicRequest{
		Model:     a.Model,
		MaxTokens: maxTokens,
		Messages:  make([]anthropicMessage, 0, len(req.Messages)),
		Stream:    true,
	}
	if req.System != "" {
		out.System = []anthropicSystemBlock{{
			Type:         "text",
			Text:         req.System,
			CacheControl: &anthropicCacheControl{Type: "ephemeral"},
		}}
	}

	appendRoleBlocks := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out.Messages); n > 0 && out.Messages[n-1].Role == role {
			if prev, ok := out.Messages[n-1].Content.([]any); ok {
				out.Messages[n-1].Content = append(prev, blocks...)
				return
			}
			if prevStr, ok := out.Messages[n-1].Content.(string); ok {
				merged := make([]any, 0, 1+len(blocks))
				if prevStr != "" {
					merged = append(merged, map[string]any{"type": "text", "text": prevStr})
				}
				merged = append(merged, blocks...)
				out.Messages[n-1].Content = merged
				return
			}
		}
		out.Messages = append(out.Messages, anthropicMessage{Role: role, Content: blocks})
	}

	for _, m := range req.Messages {
		switch m.Role {
		case User:
			var hasImg bool
			for _, img := range m.Images {
				if len(img.Data) > 0 {
					hasImg = true
					break
				}
			}
			if hasImg {
				appendRoleBlocks("user", anthropicUserBlocks(m.Text, m.Images))
			} else if n := len(out.Messages); n > 0 && out.Messages[n-1].Role == "user" {
				appendRoleBlocks("user", []any{map[string]any{"type": "text", "text": m.Text}})
			} else {
				out.Messages = append(out.Messages, anthropicMessage{Role: "user", Content: m.Text})
			}
		case ToolRole:
			appendRoleBlocks("user", []any{anthropicToolResultBlock(m)})
		case Assistant:
			if prev := m.anthropic; prev.matches(a) && len(prev.blocks) > 0 {
				blocks := make([]any, len(prev.blocks))
				for i, raw := range prev.blocks {
					blocks[i] = raw
				}
				appendRoleBlocks("assistant", blocks)
				continue
			}
			blocks := make([]any, 0, 1+len(m.Calls))
			if m.Text != "" || len(m.Calls) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
			}
			for _, call := range m.Calls {
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    call.ID,
					"name":  call.Name,
					"input": anthropicToolInput(call.Args),
				})
			}
			appendRoleBlocks("assistant", blocks)
		}
	}

	for _, t := range req.Tools {
		out.Tools = append(out.Tools, anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: anthropicToolSchema(t.Parameters),
		})
	}
	if len(out.Tools) > 0 {
		out.Tools[len(out.Tools)-1].CacheControl = &anthropicCacheControl{Type: "ephemeral"}
	}
	return out
}

func (a *Anthropic) setHeaders(hr *http.Request) {
	hr.Header.Set("User-Agent", UserAgent)
	hr.Header.Set("anthropic-version", anthropicAPIVersion)
	if a.APIKey != "" {
		hr.Header.Set("x-api-key", a.APIKey)
	}
	if a.Session != "" {
		hr.Header.Set("x-opencode-session", a.Session)
	}
}

func (a *Anthropic) httpClient() *http.Client {
	client := a.Client
	if client == nil {
		client = http.DefaultClient
	}
	// net/http copies x-api-key on redirects. Keep both the key and any
	// replayed message body on the configured origin, without mutating the
	// shared client or relaxing its redirect policy.
	guarded := *client
	guarded.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		from, to := via[0].URL, next.URL
		if from.Scheme != to.Scheme || !strings.EqualFold(from.Hostname(), to.Hostname()) || servicePort(from) != servicePort(to) {
			return errors.New("model service redirected to another origin")
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(next, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &guarded
}

func servicePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// Complete sends a streaming Messages request and reads its SSE events.
func (a *Anthropic) Complete(ctx context.Context, req Request, onDelta func(Delta)) (Response, error) {
	if onDelta == nil {
		onDelta = func(Delta) {}
	}
	payload, err := json.Marshal(a.body(req))
	if err != nil {
		return Response{}, err
	}
	url := anthropicEndpoint(a.BaseURL, "/messages")
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	a.setHeaders(hr)

	res, err := a.httpClient().Do(hr)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, fmt.Errorf("cannot reach the model service: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Response{}, apiError(res)
	}
	resp, err := readAnthropicStream(ctx, res.Body, onDelta)
	if err == nil && resp.Message.anthropic != nil {
		resp.Message.anthropic.base = strings.TrimRight(strings.TrimSpace(a.BaseURL), "/")
		resp.Message.anthropic.model = a.Model
	}
	return resp, err
}

// Models returns all pages sorted by ID without duplicates.
func (a *Anthropic) Models(ctx context.Context) ([]string, error) {
	endpoint := anthropicEndpoint(a.BaseURL, "/models")
	seen := map[string]bool{}
	cursors := map[string]bool{}
	var out []string
	var after string
	for {
		page, err := a.modelPage(ctx, endpoint, after)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Data {
			id := strings.TrimSpace(m.ID)
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		if !page.HasMore {
			break
		}
		after = strings.TrimSpace(page.LastID)
		if after == "" || cursors[after] {
			return nil, errors.New("the model list returned a missing or repeated pagination cursor")
		}
		cursors[after] = true
	}
	sort.Strings(out)
	return out, nil
}

type anthropicModelPage struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
	HasMore bool   `json:"has_more"`
	LastID  string `json:"last_id"`
}

func (a *Anthropic) modelPage(ctx context.Context, endpoint, after string) (*anthropicModelPage, error) {
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if after != "" {
		query := hr.URL.Query()
		query.Set("after_id", after)
		hr.URL.RawQuery = query.Encode()
	}
	hr.Header.Set("Accept", "application/json")
	a.setHeaders(hr)

	res, err := a.httpClient().Do(hr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("cannot reach the model service: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, apiError(res)
	}
	var body anthropicModelPage
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("the model list is not in the expected format: %w", err)
	}
	return &body, nil
}

type anthropicStreamBlock struct {
	blockType string
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	data      string
	callID    string
	callName  string
	callInput strings.Builder
	initInput json.RawMessage
}

func (b *anthropicStreamBlock) replayRaw() json.RawMessage {
	switch b.blockType {
	case "text":
		raw, _ := json.Marshal(map[string]any{
			"type": "text",
			"text": b.text.String(),
		})
		return raw
	case "thinking":
		m := map[string]any{
			"type":     "thinking",
			"thinking": b.thinking.String(),
		}
		if sig := b.signature.String(); sig != "" {
			m["signature"] = sig
		}
		raw, _ := json.Marshal(m)
		return raw
	case "redacted_thinking":
		raw, _ := json.Marshal(map[string]any{
			"type": "redacted_thinking",
			"data": b.data,
		})
		return raw
	case "tool_use":
		raw, _ := json.Marshal(map[string]any{
			"type":  "tool_use",
			"id":    b.callID,
			"name":  b.callName,
			"input": anthropicToolInput(b.toolArgs()),
		})
		return raw
	default:
		return nil
	}
}

func (b *anthropicStreamBlock) toolArgs() string {
	if b.callInput.Len() > 0 {
		return b.callInput.String()
	}
	if trimmed := bytes.TrimSpace(b.initInput); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		return string(trimmed)
	}
	return "{}"
}

func anthropicStreamError(errType, msg string) error {
	status := 500
	switch errType {
	case "invalid_request_error":
		status = 400
	case "authentication_error":
		status = 401
	case "billing_error":
		status = 402
	case "permission_error":
		status = 403
	case "not_found_error":
		status = 404
	case "conflict_error":
		status = 409
	case "request_too_large":
		status = 413
	case "rate_limit_error":
		status = 429
	case "timeout_error":
		return ErrStreamCut
	case "overloaded_error":
		status = 529
	case "api_error":
		status = 500
	}
	if msg == "" {
		msg = errType
	}
	return &APIError{Status: status, Message: msg}
}

func readAnthropicStream(ctx context.Context, r io.Reader, onDelta func(Delta)) (Response, error) {
	if onDelta == nil {
		onDelta = func(Delta) {}
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)

	var resp Response
	var text, reasoning strings.Builder
	blocks := map[int]*anthropicStreamBlock{}
	finished := false
	stopReason := ""

	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message *struct {
				Usage struct {
					InputTokens              int `json:"input_tokens"`
					CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
					CacheReadInputTokens     int `json:"cache_read_input_tokens"`
					OutputTokens             int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock *struct {
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				Thinking  string          `json:"thinking"`
				Signature string          `json:"signature"`
				Data      string          `json:"data"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				InputTokens              int `json:"input_tokens"`
				CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
				CacheReadInputTokens     int `json:"cache_read_input_tokens"`
				OutputTokens             int `json:"output_tokens"`
			} `json:"usage"`
			Error *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return Response{}, cerr
			}
			hasMore := false
			for sc.Scan() {
				t := strings.TrimSpace(sc.Text())
				if t != "" {
					hasMore = true
					break
				}
			}
			if cerr := ctx.Err(); cerr != nil {
				return Response{}, cerr
			}
			if !hasMore || sc.Err() != nil {
				return Response{}, fmt.Errorf("%w: %v", ErrStreamCut, err)
			}
			return Response{}, fmt.Errorf("invalid Anthropic event: %w", err)
		}

		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				u := ev.Message.Usage
				resp.Usage.Input = u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
				if u.OutputTokens > 0 {
					resp.Usage.Output = u.OutputTokens
				}
			}
		case "content_block_start":
			if ev.ContentBlock == nil {
				continue
			}
			cb := ev.ContentBlock
			b := &anthropicStreamBlock{
				blockType: cb.Type,
				data:      cb.Data,
				callID:    cb.ID,
				callName:  cb.Name,
				initInput: cb.Input,
			}
			if cb.Text != "" {
				b.text.WriteString(cb.Text)
				text.WriteString(cb.Text)
				onDelta(Delta{Text: cb.Text})
			}
			if cb.Thinking != "" {
				b.thinking.WriteString(cb.Thinking)
				reasoning.WriteString(cb.Thinking)
				onDelta(Delta{Reasoning: cb.Thinking})
			}
			if cb.Signature != "" {
				b.signature.WriteString(cb.Signature)
			}
			blocks[ev.Index] = b
		case "content_block_delta":
			if ev.Delta == nil {
				continue
			}
			b := blocks[ev.Index]
			if b == nil {
				b = &anthropicStreamBlock{}
				blocks[ev.Index] = b
			}
			switch ev.Delta.Type {
			case "text_delta":
				if b.blockType == "" {
					b.blockType = "text"
				}
				if ev.Delta.Text != "" {
					b.text.WriteString(ev.Delta.Text)
					text.WriteString(ev.Delta.Text)
					onDelta(Delta{Text: ev.Delta.Text})
				}
			case "thinking_delta":
				if b.blockType == "" {
					b.blockType = "thinking"
				}
				if ev.Delta.Thinking != "" {
					b.thinking.WriteString(ev.Delta.Thinking)
					reasoning.WriteString(ev.Delta.Thinking)
					onDelta(Delta{Reasoning: ev.Delta.Thinking})
				}
			case "signature_delta":
				if b.blockType == "" {
					b.blockType = "thinking"
				}
				if ev.Delta.Signature != "" {
					b.signature.WriteString(ev.Delta.Signature)
				}
			case "input_json_delta":
				if b.blockType == "" {
					b.blockType = "tool_use"
				}
				if ev.Delta.PartialJSON != "" {
					b.callInput.WriteString(ev.Delta.PartialJSON)
				}
			}
		case "content_block_stop":
			// Block accumulated; finalized in index order on message_stop.
		case "message_delta":
			if ev.Delta != nil && ev.Delta.StopReason != "" {
				stopReason = ev.Delta.StopReason
			}
			if ev.Usage != nil {
				u := ev.Usage
				if in := u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens; in > 0 {
					resp.Usage.Input = in
				}
				if u.OutputTokens > 0 {
					resp.Usage.Output = u.OutputTokens
				}
			}
		case "message_stop":
			finished = true
		case "error":
			if ev.Error != nil {
				return Response{}, anthropicStreamError(ev.Error.Type, ev.Error.Message)
			}
			return Response{}, &APIError{Status: 500, Message: "stream error"}
		}
	}

	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if err := sc.Err(); err != nil {
		return Response{}, fmt.Errorf("%w: %v", ErrStreamCut, err)
	}
	if !finished {
		return Response{}, ErrStreamCut
	}
	// A failed turn can contain complete tool blocks. Reject the entire turn
	// before making any calls available to the agent for execution or replay.
	switch stopReason {
	case "max_tokens":
		return Response{}, errors.New("the model reached its output limit (max_tokens) before completing the reply")
	case "model_context_window_exceeded":
		return Response{}, errors.New("the model reached its context window limit before completing the reply")
	case "refusal":
		return Response{}, &APIError{Status: 400, Message: "the model refused the request"}
	}

	indices := make([]int, 0, len(blocks))
	for i := range blocks {
		indices = append(indices, i)
	}
	sort.Ints(indices)

	msg := Message{
		Role:      Assistant,
		Text:      text.String(),
		Reasoning: reasoning.String(),
	}
	replay := &anthropicReplay{}
	for _, i := range indices {
		b := blocks[i]
		if b.blockType == "tool_use" {
			if b.callID == "" || b.callName == "" {
				return Response{}, errors.New("model returned a tool_use block without an id or name")
			}
			msg.Calls = append(msg.Calls, ToolCall{
				ID:   b.callID,
				Name: b.callName,
				Args: b.toolArgs(),
			})
		}
		if raw := b.replayRaw(); raw != nil {
			replay.blocks = append(replay.blocks, raw)
		}
	}
	if len(replay.blocks) > 0 {
		msg.anthropic = replay
	}
	resp.Message = msg
	return resp, nil
}

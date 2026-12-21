package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicProtocolSelection(t *testing.T) {
	for _, tc := range []struct {
		base, model, setting, want string
	}{
		{"https://api.anthropic.com/v1", "claude-opus-5-5", "", ProtocolAnthropic},
		{"https://API.ANTHROPIC.COM", "claude-sonnet-5-5", "", ProtocolAnthropic},
		{"https://gateway.anthropic.com/v1", "claude-opus-5-5", "", ProtocolAnthropic},
		{"https://api.anthropic.com.example/v1", "claude-opus-5-5", "", ProtocolChat},
		{"https://openrouter.ai/api/v1", "anthropic/claude-opus-5-5", "", ProtocolChat},
		{"https://api.anthropic.com/v1", "claude-opus-5-5", ProtocolChat, ProtocolChat},
		{"https://proxy.example.com", "claude-opus-5-5", ProtocolAnthropic, ProtocolAnthropic},
	} {
		s := Settings{BaseURL: tc.base, Model: tc.model, Protocol: tc.setting}
		_, isAnthropic := s.Provider().(*Anthropic)
		if s.EffectiveProtocol() != tc.want || isAnthropic != (tc.want == ProtocolAnthropic) {
			t.Errorf("%+v: selected %q (provider %T)", tc, s.EffectiveProtocol(), s.Provider())
		}
	}
	if p := PresetOf("anthropic"); p.ID != "anthropic" || p.BaseURL != "https://api.anthropic.com/v1" {
		t.Fatalf("unexpected anthropic preset: %+v", p)
	}
}

func TestAnthropicEndpointNormalization(t *testing.T) {
	for _, tc := range []struct{ base, resource, want string }{
		{"https://api.anthropic.com", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.anthropic.com/", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.anthropic.com/v1", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.anthropic.com/v1/", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.anthropic.com/v1/messages", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.anthropic.com/v1/messages/", "/models", "https://api.anthropic.com/v1/models"},
		{"https://proxy.example.com/anthropic/v1/models", "/messages", "https://proxy.example.com/anthropic/v1/messages"},
		{"https://proxy.example.com/messages", "/models", "https://proxy.example.com/models"},
		{"https://proxy.example.com/tenant%2Fid/v1/?region=us", "/messages", "https://proxy.example.com/tenant%2Fid/v1/messages?region=us"},
		{"https://proxy.example.com/anthropic/v1", "/models", "https://proxy.example.com/anthropic/v1/models"},
		{"https://proxy.example.com/anthropic", "/models", "https://proxy.example.com/anthropic/v1/models"},
	} {
		if got := anthropicEndpoint(tc.base, tc.resource); got != tc.want {
			t.Errorf("anthropicEndpoint(%q, %q) = %q, want %q", tc.base, tc.resource, got, tc.want)
		}
	}
}

func TestAnthropicToolLoopAndThinkingReplay(t *testing.T) {
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step++
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			t.Errorf("step %d: unexpected request %s %s", step, r.Method, r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "sk-ant-test" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("anthropic-version") != anthropicAPIVersion ||
			r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("step %d: unexpected headers %+v", step, r.Header)
		}
		var b struct {
			Model     string `json:"model"`
			MaxTokens int    `json:"max_tokens"`
			Stream    bool   `json:"stream"`
			System    []struct {
				Type         string                 `json:"type"`
				Text         string                 `json:"text"`
				CacheControl *anthropicCacheControl `json:"cache_control"`
			} `json:"system"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools []anthropicTool `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Error(err)
			return
		}
		if b.Model != "claude-opus-5-5" || b.MaxTokens != anthropicDefaultMaxTokens || !b.Stream {
			t.Errorf("step %d: unexpected body header %+v", step, b)
		}
		if len(b.System) != 1 || b.System[0].Text != "system prompt" || b.System[0].CacheControl == nil || b.System[0].CacheControl.Type != "ephemeral" {
			t.Errorf("step %d: unexpected system %+v", step, b.System)
		}
		if len(b.Tools) != 2 || b.Tools[0].Name != "read" || string(b.Tools[0].InputSchema) != `{"type":"object"}` ||
			b.Tools[0].CacheControl != nil || b.Tools[1].CacheControl == nil || b.Tools[1].CacheControl.Type != "ephemeral" {
			t.Errorf("step %d: unexpected tools %+v", step, b.Tools)
		}
		switch step {
		case 1:
			sse(w,
				`{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10,"cache_read_input_tokens":5}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"先查"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"资料"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig_abc"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"read","input":{}}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"file\":"}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"1}"}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_2","name":"fail","input":{}}}`,
				`{"type":"content_block_stop","index":2}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":12}}`,
				`{"type":"message_stop"}`,
			)
		case 2:
			// Messages must strictly alternate user -> assistant -> user, with both
			// parallel tool results coalesced into the single follow-up user turn.
			if len(b.Messages) != 3 || b.Messages[0].Role != "user" || b.Messages[1].Role != "assistant" || b.Messages[2].Role != "user" {
				t.Errorf("step 2: unexpected roles %+v", b.Messages)
				return
			}
			var assistantBlocks []map[string]any
			if err := json.Unmarshal(b.Messages[1].Content, &assistantBlocks); err != nil {
				t.Errorf("step 2: decode assistant blocks: %v", err)
				return
			}
			if len(assistantBlocks) != 3 || assistantBlocks[0]["type"] != "thinking" ||
				assistantBlocks[0]["thinking"] != "先查资料" || assistantBlocks[0]["signature"] != "sig_abc" ||
				assistantBlocks[1]["type"] != "tool_use" || assistantBlocks[1]["id"] != "toolu_1" ||
				assistantBlocks[2]["type"] != "tool_use" || assistantBlocks[2]["id"] != "toolu_2" {
				t.Errorf("step 2: assistant replay mismatch: %+v", assistantBlocks)
			}
			var toolBlocks []map[string]any
			if err := json.Unmarshal(b.Messages[2].Content, &toolBlocks); err != nil {
				t.Errorf("step 2: decode tool results: %v", err)
				return
			}
			if len(toolBlocks) != 2 || toolBlocks[0]["type"] != "tool_result" || toolBlocks[0]["tool_use_id"] != "toolu_1" ||
				toolBlocks[0]["content"] != "file one" || toolBlocks[0]["is_error"] != nil ||
				toolBlocks[1]["tool_use_id"] != "toolu_2" || toolBlocks[1]["is_error"] != true {
				t.Errorf("step 2: tool results mismatch: %+v", toolBlocks)
			}
			sse(w,
				`{"type":"message_start","message":{"id":"msg_2","usage":{"input_tokens":20}}}`,
				`{"type":"ping"}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"查"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"到了"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
				`{"type":"message_stop"}`,
			)
		default:
			t.Errorf("unexpected step %d", step)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()

	provider := (Settings{
		Protocol: ProtocolAnthropic,
		BaseURL:  srv.URL,
		Model:    "claude-opus-5-5",
		APIKey:   "sk-ant-test",
	}).Provider()

	tools := []Tool{
		{
			Spec: ToolSpec{Name: "read", Description: "read file", Parameters: json.RawMessage(`{"type":"object"}`)},
			Run: func(_ context.Context, args json.RawMessage) (string, error) {
				if string(args) != `{"file":1}` {
					t.Errorf("unexpected args: %s", args)
				}
				return "file one", nil
			},
		},
		{
			Spec: ToolSpec{Name: "fail", Description: "always fails"},
			Run: func(_ context.Context, _ json.RawMessage) (string, error) {
				return "", errors.New("boom")
			},
		},
	}

	a := Agent{System: "system prompt", Provider: provider, Tools: tools}
	var text, reasoning strings.Builder
	var step1Usage Usage
	msgs, err := a.Run(context.Background(), []Message{{Role: User, Text: "q"}}, func(e Event) {
		switch e.Kind {
		case TextDelta:
			text.WriteString(e.Text)
		case ReasoningDelta:
			reasoning.WriteString(e.Text)
		case StepDone:
			if len(e.Message.Calls) > 0 {
				step1Usage = e.Usage
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if step != 2 || text.String() != "查到了" || reasoning.String() != "先查资料" {
		t.Fatalf("step=%d text=%q reasoning=%q", step, text.String(), reasoning.String())
	}
	if step1Usage != (Usage{Input: 15, Output: 12}) {
		t.Fatalf("step1 usage=%+v, want {15 12}", step1Usage)
	}
	if len(msgs) != 4 || msgs[3].Text != "查到了" {
		t.Fatalf("unexpected added messages: %+v", msgs)
	}
}

func TestAnthropicFailedTurnsDoNotRunTools(t *testing.T) {
	for _, tc := range []struct {
		reason, wantErr string
	}{
		{"max_tokens", "max_tokens"},
		{"model_context_window_exceeded", "context window"},
		{"refusal", "refused"},
	} {
		for _, kind := range []string{"text", "tool_use"} {
			t.Run(tc.reason+"/"+kind, func(t *testing.T) {
				block := `{"type":"text","text":"partial"}`
				if kind == "tool_use" {
					// Even a complete, valid call must be discarded if the turn fails.
					block = `{"type":"tool_use","id":"call_1","name":"write","input":{}}`
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req anthropicRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 1 {
						t.Errorf("unexpected request: %v, messages=%d", err, len(req.Messages))
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					sse(w,
						fmt.Sprintf(`{"type":"content_block_start","index":0,"content_block":%s}`, block),
						`{"type":"content_block_stop","index":0}`,
						fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q}}`, tc.reason),
						`{"type":"message_stop"}`,
					)
				}))
				defer srv.Close()
				a := Agent{Provider: &Anthropic{BaseURL: srv.URL, Model: "test"}, Tools: []Tool{{
					Spec: ToolSpec{Name: "write"},
					Run: func(context.Context, json.RawMessage) (string, error) {
						t.Error("ran a tool from a failed turn")
						return "", nil
					},
				}}}
				added, err := a.Run(t.Context(), []Message{{Role: User, Text: "q"}}, nil)
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || Retryable(err) || len(added) != 0 {
					t.Fatalf("got added=%+v, err=%v, want a non-retryable %s error and no messages", added, err, tc.reason)
				}
			})
		}
	}
}

func TestAnthropicImagesInUserAndToolResult(t *testing.T) {
	imgBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a}
	wantB64 := base64.StdEncoding.EncodeToString(imgBytes)

	a := &Anthropic{BaseURL: "https://api.anthropic.com/v1", Model: "claude-opus-5-5"}
	req := a.body(Request{
		Messages: []Message{
			{Role: User, Text: "look", Images: []Image{{MIMEType: "image/png", Data: imgBytes}}},
			{Role: Assistant, Calls: []ToolCall{{ID: "c1", Name: "snap", Args: `{}`}}},
			{Role: ToolRole, CallID: "c1", Text: "captured", Images: []Image{{MIMEType: "image/jpeg", Data: imgBytes}}},
		},
	})
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Messages []struct {
			Role    string           `json:"role"`
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Messages) != 3 {
		t.Fatalf("messages len = %d", len(decoded.Messages))
	}
	// User message has image block then text block.
	if len(decoded.Messages[0].Content) != 2 || decoded.Messages[0].Content[0]["type"] != "image" {
		t.Fatalf("user content: %+v", decoded.Messages[0].Content)
	}
	src := decoded.Messages[0].Content[0]["source"].(map[string]any)
	if src["type"] != "base64" || src["media_type"] != "image/png" || src["data"] != wantB64 {
		t.Fatalf("user image source: %+v", src)
	}
	// Tool result carries text + image blocks inside content array.
	tr := decoded.Messages[2].Content[0]
	if tr["type"] != "tool_result" || tr["tool_use_id"] != "c1" {
		t.Fatalf("tool_result block: %+v", tr)
	}
	trParts, ok := tr["content"].([]any)
	if !ok || len(trParts) != 2 {
		t.Fatalf("tool_result content parts: %+v", tr["content"])
	}
}

func TestAnthropicModelsPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/gateway/v1/models" || q.Get("region") != "us" || r.Header.Get("x-api-key") != "test" {
			t.Errorf("unexpected model request: %s", r.URL)
		}
		switch q.Get("after_id") {
		case "":
			io.WriteString(w, `{"data":[{"id":"z"},{"id":"b+1"}],"has_more":true,"last_id":"b+1"}`)
		case "b+1":
			io.WriteString(w, `{"data":[{"id":"z"},{"id":"c"}],"has_more":true,"last_id":"c"}`)
		case "c":
			io.WriteString(w, `{"data":[{"id":"a"}],"has_more":false,"last_id":"a"}`)
		default:
			t.Errorf("unexpected cursor: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	p := &Anthropic{BaseURL: srv.URL + "/gateway/v1/messages/?region=us", APIKey: "test"}
	got, err := p.Models(t.Context())
	if err != nil || strings.Join(got, ",") != "a,b+1,c,z" {
		t.Fatalf("Models() = %v, %v", got, err)
	}
}

func TestAnthropicModelsPaginationErrors(t *testing.T) {
	for _, name := range []string{"missing cursor", "repeated cursor", "second page failed"} {
		t.Run(name, func(t *testing.T) {
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				switch {
				case requests > 2:
					t.Error("continued pagination after an invalid cursor")
					w.WriteHeader(http.StatusBadRequest)
				case requests == 2 && name == "second page failed":
					w.WriteHeader(http.StatusTooManyRequests)
				case requests == 2 && name == "missing cursor":
					io.WriteString(w, `{"data":[],"has_more":true}`)
				default:
					io.WriteString(w, `{"data":[{"id":"a"}],"has_more":true,"last_id":"a"}`)
				}
			}))
			defer srv.Close()
			p := &Anthropic{BaseURL: srv.URL}
			got, err := p.Models(t.Context())
			if got != nil || err == nil || Retryable(err) != (name == "second page failed") {
				t.Fatalf("Models() = %v, %v", got, err)
			}
		})
	}
}

func TestAnthropicModelsAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			if r.Header.Get("x-api-key") != "sk-ant-k" || r.Header.Get("anthropic-version") != anthropicAPIVersion {
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`)
				return
			}
			io.WriteString(w, `{"data":[{"id":"claude-sonnet-5-5"},{"id":"claude-opus-5-5"},{"id":""},{"id":"claude-opus-5-5"}]}`)
			return
		}
		if r.Header.Get("x-api-key") == "stream-overload" {
			sse(w, `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`)
			return
		}
		if r.Header.Get("x-api-key") == "stream-cut" {
			sse(w, `{"type":"message_start","message":{"id":"m1","usage":{"input_tokens":1}}}`)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
	}))
	defer srv.Close()

	p := &Anthropic{BaseURL: srv.URL + "/v1", Model: "claude-opus-5-5", APIKey: "sk-ant-k"}
	got, err := p.Models(context.Background())
	if err != nil || strings.Join(got, ",") != "claude-opus-5-5,claude-sonnet-5-5" {
		t.Fatalf("Models() = %v, %v", got, err)
	}

	// Stream overloaded_error maps to retryable 529 APIError.
	p.APIKey = "stream-overload"
	_, err = p.Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "hi"}}}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 529 || !Retryable(err) {
		t.Fatalf("overloaded stream err = %v", err)
	}

	// Truncated stream without message_stop returns ErrStreamCut (retryable).
	p.APIKey = "stream-cut"
	_, err = p.Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "hi"}}}, nil)
	if !errors.Is(err, ErrStreamCut) || !Retryable(err) {
		t.Fatalf("truncated stream err = %v", err)
	}

	// HTTP 429 error body is parsed into APIError.
	p.APIKey = "rate-limit"
	_, err = p.Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "hi"}}}, nil)
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.Message != "slow down" || !Retryable(err) {
		t.Fatalf("http 429 err = %v", err)
	}
}

func TestAnthropicFitDropsOldReplayWhenOverBudget(t *testing.T) {
	p := &Anthropic{BaseURL: "https://api.anthropic.com/v1", Model: "claude-opus-5-5"}
	bigThinking := json.RawMessage(fmt.Sprintf(`{"type":"thinking","thinking":%q,"signature":"sig"}`, strings.Repeat("a", 400)))
	msgs := []Message{
		{Role: User, Text: "first"},
		{
			Role:      Assistant,
			Text:      "ok",
			anthropic: &anthropicReplay{base: p.BaseURL, model: p.Model, blocks: []json.RawMessage{bigThinking}},
		},
		{Role: User, Text: "second"},
	}
	a := Agent{Provider: p, ContextChars: 100}
	fitted := a.fit(msgs)
	if fitted[1].anthropic != nil {
		t.Fatalf("expected old anthropic replay to be dropped when exceeding budget")
	}
}

func TestAnthropicRedactedThinkingAndCoalescing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w,
			`{"type":"message_start","message":{"id":"msg_r","usage":{"input_tokens":4}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque_blob"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"done"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
			`{"type":"message_stop"}`,
		)
	}))
	defer srv.Close()

	p := &Anthropic{BaseURL: srv.URL + "/v1", Model: "claude-opus-5-5", APIKey: "k"}
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "hi"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Message.Text != "done" || resp.Message.anthropic == nil || len(resp.Message.anthropic.blocks) != 2 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	// Follow-up request replays redacted_thinking intact and merges adjacent user turns.
	body := p.body(Request{
		Messages: []Message{
			{Role: User, Text: "u1"},
			{Role: User, Text: "u2"},
			resp.Message,
			{Role: User, Text: "u3"},
		},
	})
	if len(body.Messages) != 3 || body.Messages[0].Role != "user" || body.Messages[1].Role != "assistant" || body.Messages[2].Role != "user" {
		t.Fatalf("expected coalesced alternating messages, got %+v", body.Messages)
	}
	raw, err := json.Marshal(body.Messages[1].Content)
	if err != nil || !strings.Contains(string(raw), `"type":"redacted_thinking"`) || !strings.Contains(string(raw), `"data":"opaque_blob"`) {
		t.Fatalf("redacted_thinking not replayed: %s (%v)", raw, err)
	}
}

func TestAnthropicRedirectsStayOnConfiguredOrigin(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected cross-origin request to %s", r.URL.Path)
	}))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models", "/v1/messages":
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
		case "/gateway/v1/models":
			http.Redirect(w, r, "/available", http.StatusTemporaryRedirect)
		case "/available":
			if r.Header.Get("x-api-key") != "test-key" {
				t.Error("missing key after same-origin redirect")
			}
			fmt.Fprint(w, `{"data":[{"id":"one"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	a := &Anthropic{BaseURL: server.URL, APIKey: "test-key"}
	if _, err := a.Models(t.Context()); err == nil {
		t.Error("expected cross-origin model list redirect to fail")
	}
	if _, err := a.Complete(t.Context(), Request{}, nil); err == nil {
		t.Error("expected cross-origin message redirect to fail")
	}

	a.BaseURL += "/gateway"
	a.Client = server.Client()
	if ids, err := a.Models(t.Context()); err != nil || len(ids) != 1 || ids[0] != "one" {
		t.Fatalf("same-origin model list redirect: %v, %v", ids, err)
	}
	if a.Client.CheckRedirect != nil {
		t.Fatal("altered the caller's HTTP client")
	}
	denied := errors.New("redirects disabled by caller")
	a.Client.CheckRedirect = func(*http.Request, []*http.Request) error { return denied }
	if _, err := a.Models(t.Context()); !errors.Is(err, denied) {
		t.Fatalf("expected caller redirect policy, got %v", err)
	}
}

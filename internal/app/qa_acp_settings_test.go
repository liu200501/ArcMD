package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func TestACPReviewSecret(t *testing.T) {
	a, _ := newTestApp(t)
	for _, action := range []acp.QuestionAction{acp.QuestionAccept, acp.QuestionDecline, acp.QuestionCancel} {
		q := &qaPendingQuestion{
			parsed: &acp.ParsedQuestion{Questions: []acp.QuestionItem{{IsSecret: true, AllowCustomAnswer: true}, {AllowCustomAnswer: true}}},
			custom: []string{" example-secret ", "ordinary"}, selected: [][]string{{"secret choice"}, nil},
			ch: make(chan acp.QuestionResponse, 1),
		}
		turn := &qaTurn{pendingQuestion: q}
		if q.summaryText() != "ordinary" {
			t.Fatal("summary contains a secret field")
		}
		if action == acp.QuestionCancel {
			a.cancelQAQuestion(turn)
		} else {
			a.resolveQAQuestion(turn, action == acp.QuestionAccept)
		}
		if q.summaryText() != "ordinary" || q.custom[0] != "" || len(q.selected[0]) != 0 {
			t.Errorf("secret retained after %s", action)
		}
		select {
		case result := <-q.ch:
			if result.Action != action || (action == acp.QuestionAccept && (len(result.Answers) != 2 || result.Answers[0].Custom != " example-secret ")) || (action != acp.QuestionAccept && len(result.Answers) > 0) {
				t.Errorf("incorrect secret response for %s", action)
			}
		default:
			t.Fatal("missing question response")
		}
	}
}

type reviewTransport func(*http.Request) (*http.Response, error)

func (t reviewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

// Intercept the request in memory, before any DNS or network operation.
func TestACPReviewClipRoute(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.AI = prefs.AI{Backend: prefs.AIBackendACP, ACPPreset: acp.PresetCodex, BaseURL: "https://previous.invalid/api", Model: "previous-model"}
	a.qa.keyRead = true
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	var clipped bool
	http.DefaultClient = &http.Client{Transport: reviewTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		raw, _ := io.ReadAll(r.Body)
		clipped = r.URL.Host == "previous.invalid" && strings.Contains(string(raw), "sample-article")
		return nil, errors.New("test double; offline")
	})}
	for _, status := range []func() (any, error){a.ctlClipPing, a.ctlClipContext} {
		value, err := status()
		if err != nil {
			t.Fatal(err)
		}
		got := value.(map[string]any)
		if got["aiReady"] != false || got["aiModel"] != "" {
			t.Fatal("clipper reported previous provider available")
		}
	}
	_, err := a.handleClipAIAsync(context.Background(), []byte(`{"content":"sample-article"}`))
	if err == nil || clipped {
		t.Error("clip.ai built a request containing the article for the previous API backend with ACP selected")
	}
}

func TestACPReviewCustomFetch(t *testing.T) {
	a, tt := newTestApp(t)
	a.qa.sync = true
	a.prefs.AI = prefs.AI{Backend: prefs.AIBackendACP, ACPPreset: acp.PresetCustom}
	st := a.acpState()
	st.detectedChecked = true
	fetched := false
	st.discover = func(_ context.Context, cfg acp.DiscoverConfig) (*acp.DiscoveryResult, error) {
		fetched = true
		return &acp.DiscoveryResult{}, nil
	}
	a.openSettings(tabAI)
	settle(tt)
	if err := tt.Click("启动命令"); err != nil {
		t.Fatal(err)
	}
	tt.Type("example")
	settle(tt)
	if a.prefs.AI.ACPCommand != "example" {
		t.Fatalf("command not set, got %q", a.prefs.AI.ACPCommand)
	}
	scrollSettingsTo(t, tt, "获取模型")
	settle(tt)
	if b, ok := tt.AccessNamed("获取模型"); ok && b.Disabled {
		t.Fatal("fetch models is still disabled with a valid custom command")
	}
	if err := tt.Click("获取模型"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !fetched {
		t.Error("fetch models stayed disabled after entering a valid command")
	}
}

func TestACPReviewPresetEnvironment(t *testing.T) {
	a, tt := newTestApp(t)
	a.qa.sync = true
	a.prefs.AI = prefs.AI{Backend: prefs.AIBackendACP, ACPPreset: acp.PresetCodex, ACPEnv: map[string]string{"EXAMPLE_PROFILE": "first"}}
	st := a.acpState()
	st.detectedChecked = true
	a.openSettings(tabAI)
	settle(tt)
	if err := tt.Click("Codex CLI"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.prefs.AI.ACPPreset != acp.PresetClaudeCode {
		t.Fatal("preset selection did not take effect")
	}
	if a.prefs.AI.ACPEnv["EXAMPLE_PROFILE"] == "first" || strings.Contains(st.envInput, "first") {
		t.Error("new preset inherited environment overrides from the previous one")
	}
}

func TestACPModelCacheTracksEnvironment(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.AI = prefs.AI{Backend: prefs.AIBackendACP, ACPPreset: acp.PresetCodex, ACPEnv: map[string]string{"PROFILE": "one", "TOKEN": "example-secret"}}
	st := a.acpState()
	st.modelsFor = a.acpModelsKey()
	st.models = []string{"model-one"}
	a.prefs.AI.ACPEnv = map[string]string{"TOKEN": "example-secret", "PROFILE": "one"}
	if a.acpModelsKey() != st.modelsFor || strings.Contains(st.modelsFor, "example-secret") {
		t.Fatal("cache key is unstable or contains plaintext")
	}
	a.prefs.AI.ACPEnv["PROFILE"] = "two"
	a.dropStaleACPModels()
	if len(st.models) > 0 || st.modelsFor != "" {
		t.Fatal("old environment's model list was reused")
	}
}

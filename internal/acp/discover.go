// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// ModelCapabilities describes per-model options discovered from an ACP agent.
type ModelCapabilities struct {
	EffortLevels []string `json:"effortLevels,omitempty"`
	SupportsFast bool     `json:"supportsFast,omitempty"`
}

// DiscoveryResult contains the models and per-model capabilities returned by a
// throwaway ACP discovery session.
type DiscoveryResult struct {
	AgentName    string                       `json:"agentName,omitempty"`
	AgentVersion string                       `json:"agentVersion,omitempty"`
	Models       []string                     `json:"models,omitempty"`
	DefaultModel string                       `json:"defaultModel,omitempty"`
	Capabilities map[string]ModelCapabilities `json:"capabilities,omitempty"`
}

// DiscoverConfig specifies how to launch a temporary ACP discovery session.
type DiscoverConfig struct {
	Host       Host
	PresetID   string
	Command    string
	Args       []string
	AuthMethod string
	APIKey     string
	Env        map[string]string
	Cwd        string
	Timeout    time.Duration
	Spawn      SpawnFunc
	Stderr     io.Writer
}

const (
	maxDiscoverModelProbes    = 32
	discoverModelProbeTimeout = 5 * time.Second
)

// Discover launches a short-lived ACP session (`initialize` + `session/new`),
// probes available models and per-model thinking-depth capabilities, and shuts
// down the subprocess cleanly. If an `npx` launch fails on the first try (not
// due to missing `npx` binary), it purges the isolated npx cache and retries once.
func Discover(ctx context.Context, cfg DiscoverConfig) (*DiscoveryResult, error) {
	host := cfg.Host
	if host.GOOS == "" {
		host = DefaultHost()
	}
	resolved := host.ResolveLaunch(cfg.PresetID, cfg.Command, cfg.Args)
	if resolved.Command == "" {
		return nil, errors.New("ACP 启动命令不能为空")
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = time.Duration(InitTimeoutMs(resolved.Launcher)) * time.Millisecond
	}
	tries := 1
	if resolved.Launcher == "npx" {
		tries = 2
	}

	displayCmd := cfg.Command
	if displayCmd == "" {
		displayCmd = PresetOf(cfg.PresetID).Command
	}
	if displayCmd == "" {
		displayCmd = resolved.Command
	}

	for try := 1; ; try++ {
		res, stderrText, timedOut, err := discoverOnce(ctx, host, cfg, resolved, timeout)
		if err == nil {
			return res, nil
		}
		var spawnErr *SpawnError
		if try >= tries || errors.As(err, &spawnErr) || ctx.Err() != nil {
			return nil, formatStartupFailure(displayCmd, err, stderrText, timedOut)
		}
		host.PurgeNpxCache()
	}
}

func discoverOnce(
	ctx context.Context,
	host Host,
	cfg DiscoverConfig,
	resolved ResolvedLaunch,
	timeout time.Duration,
) (*DiscoveryResult, string, bool, error) {
	spawn := cfg.Spawn
	if spawn == nil {
		spawn = SpawnProcess
	}
	cwd := cfg.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	if cwd == "" {
		cwd = os.TempDir()
	}

	ring := &stderrRing{}
	var stderrW io.Writer = ring
	if cfg.Stderr != nil {
		stderrW = io.MultiWriter(cfg.Stderr, ring)
	}

	env := host.BuildEnv(cfg.PresetID, resolved, cfg.APIKey, cfg.Env)
	proc, err := spawn(resolved.Command, resolved.Args, cwd, env, stderrW)
	if err != nil {
		return nil, ring.String(), false, err
	}
	defer func() {
		_ = proc.Kill()
		_ = proc.Stdout.Close()
	}()

	client := NewClient(proc.Stdout, proc.Stdin, ClientCallbacks{})
	defer client.Conn.Close()

	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	initResp, err := client.Initialize(tctx)
	if err != nil {
		timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		return nil, ring.String(), timedOut, err
	}

	authID := EffectiveAuthMethod(cfg.PresetID, cfg.Command, cfg.AuthMethod, resolved)
	if authID != "" {
		if err := client.Authenticate(tctx, authID); err != nil {
			timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
			return nil, ring.String(), timedOut, err
		}
	}

	rawSess, err := client.NewSession(tctx, map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	if err != nil {
		timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		return nil, ring.String(), timedOut, err
	}

	var sess SessionResponse
	_ = json.Unmarshal(rawSess, &sess)

	models, curModel := AvailableModels(&sess)
	out := &DiscoveryResult{
		Models:       models,
		DefaultModel: curModel,
		Capabilities: map[string]ModelCapabilities{},
	}
	if info, ok := initResp["agentInfo"].(map[string]any); ok {
		out.AgentName, _ = info["name"].(string)
		out.AgentVersion, _ = info["version"].(string)
	}

	recordCaps := func(mid string, r *SessionResponse) {
		if mid == "" || r == nil {
			return
		}
		caps := ModelCapabilities{
			EffortLevels: NormalizedEffortLevels(r),
			SupportsFast: FindFastConfigOption(r) != nil,
		}
		if len(caps.EffortLevels) > 0 || caps.SupportsFast {
			out.Capabilities[mid] = caps
		}
	}

	if curModel != "" {
		recordCaps(curModel, &sess)
	}

	modelOpt := FindModelConfigOption(&sess)
	if modelOpt != nil && len(models) > 1 && sess.SessionID != "" {
		configID, _ := modelOpt.ID.(string)
		if configID != "" {
			pctx, pcancel := context.WithTimeout(tctx, discoverModelProbeTimeout)
			probed := 0
			seen := map[string]bool{curModel: true}
			for _, mid := range models {
				if mid == "" || seen[mid] {
					continue
				}
				seen[mid] = true
				if probed >= maxDiscoverModelProbes || pctx.Err() != nil {
					break
				}
				probed++
				rawOpt, perr := client.SetConfigOption(pctx, sess.SessionID, configID, mid)
				if perr != nil {
					var re *RequestError
					if pctx.Err() != nil || (errors.As(perr, &re) && re.Code == -32601) {
						break
					}
					continue
				}
				var next SessionResponse
				updateConfigOptionsFromRaw(&next, rawOpt)
				if len(next.ConfigOptions) > 0 {
					recordCaps(mid, &next)
				}
			}
			pcancel()
		}
	}

	if sess.SessionID != "" {
		cctx, ccancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = client.CloseSession(cctx, sess.SessionID)
		ccancel()
	}

	return out, "", false, nil
}

func formatStartupFailure(command string, err error, stderr string, timedOut bool) error {
	var spawnErr *SpawnError
	if errors.As(err, &spawnErr) {
		return fmt.Errorf("无法启动 %q：未在本机 PATH 中找到可执行文件 (%v)", command, spawnErr.Err)
	}
	if timedOut {
		if said := StartupErrorText(stderr); said != "" {
			return fmt.Errorf("%q 启动超时：%s", command, said)
		}
		return fmt.Errorf("%q 响应超时，请确认已安装并完成登录", command)
	}
	var re *RequestError
	msg := err.Error()
	if errors.As(err, &re) {
		msg = re.Detail()
	}
	if errors.Is(err, ErrConnectionClosed) || msg == "" {
		if said := StartupErrorText(stderr); said != "" {
			return fmt.Errorf("%q 启动失败：%s", command, said)
		}
		return fmt.Errorf("%q 进程已退出，请检查命令行是否已登录", command)
	}
	if said := StartupErrorText(stderr); said != "" && said != msg {
		return fmt.Errorf("%s (%s)", msg, said)
	}
	return errors.New(msg)
}

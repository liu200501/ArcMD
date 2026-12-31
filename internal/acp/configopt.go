// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// SelectValue represents one option (or nested option group) inside an ACP
// select ConfigOption.
type SelectValue struct {
	Value   any           `json:"value,omitempty"`
	Name    any           `json:"name,omitempty"`
	Options []SelectValue `json:"options,omitempty"`
}

// ConfigOption represents one session configuration option advertised by an
// ACP agent in session/new or session/set_config_option.
type ConfigOption struct {
	ID           any           `json:"id,omitempty"`
	Name         any           `json:"name,omitempty"`
	Category     any           `json:"category,omitempty"`
	Type         any           `json:"type,omitempty"`
	CurrentValue any           `json:"currentValue,omitempty"`
	Options      []SelectValue `json:"options,omitempty"`
}

// LegacyModels represents the older ACP unstable models block.
type LegacyModels struct {
	CurrentModelID  string `json:"currentModelId,omitempty"`
	AvailableModels []struct {
		ModelID string `json:"modelId,omitempty"`
		Name    string `json:"name,omitempty"`
	} `json:"availableModels,omitempty"`
}

// SessionResponse captures the model and option capabilities returned by
// session/new, session/resume, or session/load.
type SessionResponse struct {
	SessionID     string         `json:"sessionId,omitempty"`
	Models        *LegacyModels  `json:"models,omitempty"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

// EffortOrder lists standardized thinking-depth levels in ascending order.
var EffortOrder = []string{"low", "medium", "high", "xhigh", "max", "ultra"}

var thoughtLevelIDs = []string{"reasoning_effort", "effort", "thought_level"}

func isSelectOption(o *ConfigOption) bool {
	if o == nil {
		return false
	}
	_, ok := o.ID.(string)
	return ok && (o.Type == nil || o.Type == "" || o.Type == "select")
}

// FindModelConfigOption locates the primary model selector ConfigOption.
func FindModelConfigOption(r *SessionResponse) *ConfigOption {
	if r == nil {
		return nil
	}
	for i := range r.ConfigOptions {
		if o := &r.ConfigOptions[i]; isSelectOption(o) && o.Category == "model" {
			return o
		}
	}
	for i := range r.ConfigOptions {
		if o := &r.ConfigOptions[i]; isSelectOption(o) && o.ID == "model" {
			return o
		}
	}
	return nil
}

// FindThoughtLevelConfigOption locates the reasoning-effort / thought-level
// selector ConfigOption for the current model.
func FindThoughtLevelConfigOption(r *SessionResponse) *ConfigOption {
	if r == nil {
		return nil
	}
	for i := range r.ConfigOptions {
		if o := &r.ConfigOptions[i]; isSelectOption(o) && o.Category == "thought_level" {
			return o
		}
	}
	for i := range r.ConfigOptions {
		if o := &r.ConfigOptions[i]; isSelectOption(o) {
			id, _ := o.ID.(string)
			if slices.Contains(thoughtLevelIDs, id) {
				return o
			}
		}
	}
	return nil
}

// FindFastConfigOption locates a boolean or select "fast" / "service_tier" option.
func FindFastConfigOption(r *SessionResponse) *ConfigOption {
	if r == nil {
		return nil
	}
	for i := range r.ConfigOptions {
		o := &r.ConfigOptions[i]
		id, _ := o.ID.(string)
		switch strings.ToLower(id) {
		case "fast", "fast_mode", "service_tier":
			return o
		}
	}
	return nil
}

// OptionValues flattens string option values from a select ConfigOption.
func OptionValues(o *ConfigOption) []string {
	if o == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, v := range o.Options {
		items := []SelectValue{v}
		if len(v.Options) > 0 {
			items = v.Options
		}
		for _, it := range items {
			s, ok := it.Value.(string)
			if ok && s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// AvailableModels extracts the list of model IDs and the active default model
// from a SessionResponse (supporting both ConfigOptions and LegacyModels).
func AvailableModels(r *SessionResponse) (models []string, current string) {
	if r == nil {
		return nil, ""
	}
	if o := FindModelConfigOption(r); o != nil {
		models = OptionValues(o)
		current, _ = o.CurrentValue.(string)
		if current == "" && len(models) > 0 {
			current = models[0]
		}
		return models, current
	}
	if r.Models != nil {
		seen := map[string]bool{}
		for _, m := range r.Models.AvailableModels {
			if m.ModelID != "" && !seen[m.ModelID] {
				seen[m.ModelID] = true
				models = append(models, m.ModelID)
			}
		}
		current = r.Models.CurrentModelID
		if current == "" && len(models) > 0 {
			current = models[0]
		}
	}
	return models, current
}

// NormalizedEffortLevels filters raw agent effort options into canonical
// ArcMD/Alma effort levels ("off", "low", "medium", "high", "xhigh", "max").
func NormalizedEffortLevels(r *SessionResponse) []string {
	o := FindThoughtLevelConfigOption(r)
	if o == nil {
		return nil
	}
	vals := OptionValues(o)
	if len(vals) == 0 {
		return nil
	}
	var out []string
	if slices.Contains(vals, "none") || slices.Contains(vals, "off") || slices.Contains(vals, "minimal") {
		out = append(out, "off")
	}
	for _, lvl := range EffortOrder {
		if slices.Contains(vals, lvl) {
			out = append(out, lvl)
		}
	}
	return out
}

// ResolveEffortWireValue maps a user-chosen effort setting ("", "off", "low",
// "medium", "high", "xhigh", "max") to the closest value supported by the
// agent's current model. Empty returns "" (leave agent default).
func ResolveEffortWireValue(desired string, available []string) string {
	desired = strings.ToLower(strings.TrimSpace(desired))
	if desired == "" || len(available) == 0 {
		return ""
	}
	if desired == "off" {
		for _, cand := range []string{"none", "off", "minimal", "default"} {
			if slices.Contains(available, cand) {
				return cand
			}
		}
		return ""
	}
	if slices.Contains(available, desired) {
		return desired
	}
	targetRank := slices.Index(EffortOrder, desired)
	if targetRank < 0 {
		return ""
	}
	// Fall back to highest supported rank <= targetRank, else lowest supported rank.
	best := ""
	bestRank := -1
	lowest := ""
	lowestRank := len(EffortOrder)
	for _, v := range available {
		rk := slices.Index(EffortOrder, v)
		if rk < 0 {
			continue
		}
		if rk <= targetRank && rk > bestRank {
			bestRank, best = rk, v
		}
		if rk < lowestRank {
			lowestRank, lowest = rk, v
		}
	}
	if best != "" {
		return best
	}
	return lowest
}

// ApplySessionModel switches the live ACP session to modelID via
// session/set_config_option (preferred) or legacy session/set_model, updating
// resp.ConfigOptions in place when the agent returns refreshed options.
func ApplySessionModel(ctx context.Context, client *Client, sessionID string, resp *SessionResponse, modelID string) error {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" || client == nil || sessionID == "" {
		return nil
	}
	if o := FindModelConfigOption(resp); o != nil {
		vals := OptionValues(o)
		if modelID == "default" && !slices.Contains(vals, "default") {
			return nil
		}
		if cur, _ := o.CurrentValue.(string); cur == modelID {
			return nil
		}
		idStr, _ := o.ID.(string)
		raw, err := client.SetConfigOption(ctx, sessionID, idStr, modelID)
		if err != nil {
			return err
		}
		o.CurrentValue = modelID
		updateConfigOptionsFromRaw(resp, raw)
		if updated := FindModelConfigOption(resp); updated != nil {
			if cur, _ := updated.CurrentValue.(string); cur != "" && cur != modelID && modelID != "default" {
				return fmt.Errorf("agent selected model %q", cur)
			}
		}
		return nil
	}
	if modelID == "default" {
		return nil
	}
	return client.SetModel(ctx, sessionID, modelID)
}

// ApplySessionEffort applies the desired thinking depth on the live session
// after any model switch has refreshed resp.ConfigOptions.
func ApplySessionEffort(ctx context.Context, client *Client, sessionID string, resp *SessionResponse, effort string) error {
	if effort == "" {
		return nil
	}
	o := FindThoughtLevelConfigOption(resp)
	wire := ResolveEffortWireValue(effort, OptionValues(o))
	if wire == "" || (effort != "off" && wire != effort) {
		return fmt.Errorf("unsupported thinking level, choose an available level or the agent default")
	}
	if cur, _ := o.CurrentValue.(string); cur == wire {
		return nil
	}
	idStr, _ := o.ID.(string)
	raw, err := client.SetConfigOption(ctx, sessionID, idStr, wire)
	if err != nil {
		return err
	}
	o.CurrentValue = wire
	updateConfigOptionsFromRaw(resp, raw)
	if updated := FindThoughtLevelConfigOption(resp); updated != nil {
		if cur, _ := updated.CurrentValue.(string); cur != "" && cur != wire {
			return fmt.Errorf("agent selected thinking level %q", cur)
		}
	}
	return nil
}

func updateConfigOptionsFromRaw(resp *SessionResponse, raw json.RawMessage) {
	if resp == nil || len(raw) == 0 {
		return
	}
	var next struct {
		ConfigOptions []ConfigOption `json:"configOptions"`
	}
	if json.Unmarshal(raw, &next) == nil && len(next.ConfigOptions) > 0 {
		resp.ConfigOptions = next.ConfigOptions
	}
}

// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// QuestionOption is one selectable choice in an ACP AskUserQuestion prompt.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Preview     string `json:"preview,omitempty"`
}

// QuestionItem describes one question inside an interactive ACP elicitation or
// permission-wrapped AskUserQuestion request.
type QuestionItem struct {
	Header            string           `json:"header,omitempty"`
	Question          string           `json:"question"`
	MultiSelect       bool             `json:"multiSelect,omitempty"`
	AllowCustomAnswer bool             `json:"allowCustomAnswer,omitempty"`
	IsSecret          bool             `json:"isSecret,omitempty"`
	Options           []QuestionOption `json:"options,omitempty"`
}

// QuestionAnswer holds the user's response to one QuestionItem.
type QuestionAnswer struct {
	Selected []string `json:"selected,omitempty"`
	Custom   string   `json:"custom,omitempty"`
}

// ParsedQuestion holds the normalized UI questions alongside the wire mapping
// needed to encode the user's answers back to Claude Code, Codex, or agy.
type ParsedQuestion struct {
	Source          string              `json:"source"` // "claude" | "codex"
	Kind            string              `json:"kind"`   // "elicitation" | "permission"
	Questions       []QuestionItem      `json:"questions"`
	FieldKeys       []string            `json:"fieldKeys,omitempty"`
	CustomFieldKeys []*string           `json:"customFieldKeys,omitempty"`
	AnswerKeys      []string            `json:"answerKeys,omitempty"`
	OptionValues    []map[string]string `json:"optionValues,omitempty"`
}

const claudeOptionMetaKey = "_claude/askUserQuestionOption"

// orderedObjectKeys reads the top-level keys of a JSON object in wire order.
func orderedObjectKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			break
		}
		ks, ok := kt.(string)
		if !ok {
			break
		}
		keys = append(keys, ks)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			break
		}
	}
	return keys
}

func enumOptionSource(prop map[string]any) []any {
	if a, ok := prop["oneOf"].([]any); ok {
		return a
	}
	if a, ok := prop["enum"].([]any); ok {
		return a
	}
	if items, ok := prop["items"].(map[string]any); ok {
		if a, ok := items["anyOf"].([]any); ok {
			return a
		}
		if a, ok := items["enum"].([]any); ok {
			return a
		}
	}
	return nil
}

func isFreeTextProp(prop map[string]any) bool {
	_, oneOf := prop["oneOf"].([]any)
	_, enum := prop["enum"].([]any)
	return prop["type"] == "string" && !oneOf && !enum
}

func isAgyFreeQuestionKey(k string) bool {
	if len(k) < 2 || k[0] != 'q' {
		return false
	}
	for i := 1; i < len(k); i++ {
		if k[i] < '0' || k[i] > '9' {
			return false
		}
	}
	return true
}

func isMultiSelectProp(prop map[string]any) bool {
	_, items := prop["items"].(map[string]any)
	return prop["type"] == "array" || items
}

func parseElicitationOptions(src []any) ([]QuestionOption, map[string]string) {
	var out []QuestionOption
	values := map[string]string{}
	hasLabel := func(lbl string) bool {
		for _, o := range out {
			if o.Label == lbl {
				return true
			}
		}
		return false
	}
	for _, e := range src {
		if s, ok := e.(string); ok {
			out = append(out, QuestionOption{Label: s})
			continue
		}
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		label, ok := m["const"].(string)
		if !ok {
			continue
		}
		title, _ := m["title"].(string)
		var desc, preview string
		descSet := false
		if meta, ok := m["_meta"].(map[string]any); ok {
			if d, ok := meta[claudeOptionMetaKey].(map[string]any); ok {
				desc, descSet = d["description"].(string)
				preview, _ = d["preview"].(string)
			}
		}
		if title != "" && title != label {
			if rest, has := strings.CutPrefix(title, label+" — "); has {
				if !descSet {
					desc = rest
				}
			} else if !descSet && !hasLabel(title) {
				values[title] = label
				label = title
			}
		}
		out = append(out, QuestionOption{Label: label, Description: desc, Preview: preview})
	}
	return out, values
}

// ParseElicitation parses an ACP `elicitation/create` form request into a
// structured ParsedQuestion, returning nil if it is not a form question.
func ParseElicitation(raw json.RawMessage) *ParsedQuestion {
	var req struct {
		Mode            string `json:"mode"`
		Message         string `json:"message"`
		RequestedSchema struct {
			Properties json.RawMessage `json:"properties"`
		} `json:"requestedSchema"`
	}
	if json.Unmarshal(raw, &req) != nil || req.Mode != "form" || len(req.RequestedSchema.Properties) == 0 {
		return nil
	}
	var propsMap map[string]map[string]any
	if json.Unmarshal(req.RequestedSchema.Properties, &propsMap) != nil || len(propsMap) == 0 {
		return nil
	}
	keys := orderedObjectKeys(req.RequestedSchema.Properties)
	if len(keys) == 0 {
		for k := range propsMap {
			keys = append(keys, k)
		}
	}

	type propEntry struct {
		key  string
		prop map[string]any
	}
	var questions []propEntry
	freeText := map[string]bool{}
	for _, k := range keys {
		p, ok := propsMap[k]
		if !ok {
			continue
		}
		switch {
		case enumOptionSource(p) != nil || (isFreeTextProp(p) && isAgyFreeQuestionKey(k)):
			questions = append(questions, propEntry{key: k, prop: p})
		case isFreeTextProp(p):
			freeText[k] = true
		}
	}
	if len(questions) == 0 {
		return nil
	}

	single := len(questions) == 1
	out := &ParsedQuestion{
		Source: "claude",
		Kind:   "elicitation",
	}
	for _, q := range questions {
		header, _ := q.prop["title"].(string)
		desc, _ := q.prop["description"].(string)
		var customKey *string
		for _, suffix := range []string{"_custom", "_other"} {
			if freeText[q.key+suffix] {
				ck := q.key + suffix
				customKey = &ck
				break
			}
		}
		question := firstNonEmptyStr(desc, req.Message, header)
		if single {
			question = firstNonEmptyStr(req.Message, desc, header)
		}
		if customKey != nil && strings.HasSuffix(*customKey, "_other") && desc == "" {
			question, header = header, ""
		}
		if header != "" && (question == header || strings.HasSuffix(question, "] "+header)) {
			header = ""
		}
		opts, values := parseElicitationOptions(enumOptionSource(q.prop))
		out.Questions = append(out.Questions, QuestionItem{
			Header:            header,
			Question:          question,
			MultiSelect:       isMultiSelectProp(q.prop),
			IsSecret:          q.prop["format"] == "password" || q.prop["isSecret"] == true || q.prop["writeOnly"] == true,
			AllowCustomAnswer: customKey != nil || len(freeText) > 0 || len(opts) == 0,
			Options:           opts,
		})
		out.FieldKeys = append(out.FieldKeys, q.key)
		out.CustomFieldKeys = append(out.CustomFieldKeys, customKey)
		out.OptionValues = append(out.OptionValues, values)
	}
	out.AnswerKeys = append([]string(nil), out.FieldKeys...)
	return out
}

// ParsePermissionQuestion parses questions embedded inside `session/request_permission`
// `_meta` (used by Claude Code's `askUserQuestion` and Codex's `requestUserInput`).
func ParsePermissionQuestion(meta any) *ParsedQuestion {
	m, ok := meta.(map[string]any)
	if !ok || m == nil {
		return nil
	}
	if cc, ok := m["claudeCode"].(map[string]any); ok {
		if p := parseClaudePermissionMeta(cc); p != nil {
			return p
		}
	}
	if cx, ok := m["codex"].(map[string]any); ok {
		if p := parseCodexPermissionMeta(cx); p != nil {
			return p
		}
	}
	return nil
}

type rawQuestionRef struct{ id, question, header string }

func uniqueField(qs []rawQuestionRef, val string, get func(rawQuestionRef) string) bool {
	if strings.TrimSpace(val) == "" {
		return false
	}
	n := 0
	for _, q := range qs {
		if get(q) == val {
			n++
		}
	}
	return n == 1
}

func answerKeyForIndex(qs []rawQuestionRef, idx int) string {
	q := qs[idx]
	if q.id != "" && uniqueField(qs, q.id, func(x rawQuestionRef) string { return x.id }) {
		return q.id
	}
	if uniqueField(qs, q.question, func(x rawQuestionRef) string { return x.question }) {
		return q.question
	}
	if uniqueField(qs, q.header, func(x rawQuestionRef) string { return x.header }) {
		return q.header
	}
	return strconv.Itoa(idx)
}

func parseClaudePermissionMeta(cc map[string]any) *ParsedQuestion {
	raw, ok := cc["askUserQuestion"].(map[string]any)
	if !ok {
		return nil
	}
	rqs, ok := raw["questions"].([]any)
	if !ok || len(rqs) == 0 {
		return nil
	}
	allowCustom, _ := raw["allowCustomAnswer"].(bool)
	var items []QuestionItem
	var raws []rawQuestionRef
	for _, x := range rqs {
		rq, ok := x.(map[string]any)
		if !ok {
			return nil
		}
		question, ok1 := rq["question"].(string)
		header, ok2 := rq["header"].(string)
		ros, ok3 := rq["options"].([]any)
		if !ok1 || !ok2 || !ok3 {
			return nil
		}
		var opts []QuestionOption
		for _, y := range ros {
			ro, ok := y.(map[string]any)
			if !ok {
				return nil
			}
			lbl, ok := ro["label"].(string)
			if !ok {
				return nil
			}
			desc, _ := ro["description"].(string)
			prev, _ := ro["preview"].(string)
			opts = append(opts, QuestionOption{Label: lbl, Description: desc, Preview: prev})
		}
		multi, _ := rq["multiSelect"].(bool)
		items = append(items, QuestionItem{
			Header:            header,
			Question:          question,
			MultiSelect:       multi,
			IsSecret:          rq["isSecret"] == true || rq["is_secret"] == true,
			AllowCustomAnswer: allowCustom,
			Options:           opts,
		})
		raws = append(raws, rawQuestionRef{question: question, header: header})
	}
	out := &ParsedQuestion{
		Source:          "claude",
		Kind:            "permission",
		Questions:       items,
		CustomFieldKeys: make([]*string, len(items)),
	}
	for i := range raws {
		out.AnswerKeys = append(out.AnswerKeys, answerKeyForIndex(raws, i))
	}
	return out
}

func parseCodexPermissionMeta(cx map[string]any) *ParsedQuestion {
	raw, ok := cx["requestUserInput"].(map[string]any)
	if !ok {
		return nil
	}
	rqs, ok := raw["questions"].([]any)
	if !ok || len(rqs) == 0 {
		return nil
	}
	var items []QuestionItem
	var raws []rawQuestionRef
	for _, x := range rqs {
		rq, ok := x.(map[string]any)
		if !ok {
			return nil
		}
		id, ok1 := rq["id"].(string)
		question, ok2 := rq["question"].(string)
		header, ok3 := rq["header"].(string)
		if !ok1 || !ok2 || !ok3 {
			return nil
		}
		var opts []QuestionOption
		if rawOpts, has := rq["options"]; has {
			ros, ok := rawOpts.([]any)
			if !ok {
				return nil
			}
			for _, y := range ros {
				ro, ok := y.(map[string]any)
				if !ok {
					return nil
				}
				lbl, ok := ro["label"].(string)
				if !ok {
					return nil
				}
				desc, _ := ro["description"].(string)
				opts = append(opts, QuestionOption{Label: lbl, Description: desc})
			}
		}
		isOther := rq["isOther"] == true || rq["is_other"] == true
		isSecret := rq["isSecret"] == true || rq["is_secret"] == true
		items = append(items, QuestionItem{
			Header:            header,
			Question:          question,
			AllowCustomAnswer: isOther || len(opts) == 0,
			IsSecret:          isSecret,
			Options:           opts,
		})
		raws = append(raws, rawQuestionRef{id: id, question: question, header: header})
	}
	out := &ParsedQuestion{
		Source:          "codex",
		Kind:            "permission",
		Questions:       items,
		CustomFieldKeys: make([]*string, len(items)),
	}
	for i := range raws {
		out.AnswerKeys = append(out.AnswerKeys, answerKeyForIndex(raws, i))
	}
	return out
}

func normalizedQuestionValue(q QuestionItem, answers []QuestionAnswer, idx int) any {
	if idx >= len(answers) {
		return nil
	}
	a := answers[idx]
	if q.IsSecret && a.Custom != "" {
		return a.Custom
	}
	if custom := strings.TrimSpace(a.Custom); custom != "" {
		return custom
	}
	var sel []string
	for _, s := range a.Selected {
		if s != "" {
			sel = append(sel, s)
		}
	}
	if len(sel) == 0 {
		return nil
	}
	if q.MultiSelect {
		return sel
	}
	return sel[0]
}

// BuildElicitationContent encodes user answers into the `content` object of an
// `elicitation/create` response (`{"action": "accept", "content": ...}`).
func BuildElicitationContent(p *ParsedQuestion, answers []QuestionAnswer) map[string]any {
	content := map[string]any{}
	if p == nil {
		return content
	}
	for i, q := range p.Questions {
		custom := ""
		if i < len(answers) {
			custom = answers[i].Custom
			if !q.IsSecret {
				custom = strings.TrimSpace(custom)
			}
		}
		fieldKey := ""
		if i < len(p.FieldKeys) {
			fieldKey = p.FieldKeys[i]
		}
		var customKey *string
		if i < len(p.CustomFieldKeys) {
			customKey = p.CustomFieldKeys[i]
		}
		if custom != "" {
			if customKey != nil {
				content[*customKey] = custom
			} else if fieldKey != "" {
				content[fieldKey] = custom
			}
			continue
		}
		val := normalizedQuestionValue(q, answers, i)
		if val == nil || fieldKey == "" {
			continue
		}
		var valMap map[string]string
		if i < len(p.OptionValues) {
			valMap = p.OptionValues[i]
		}
		mapWire := func(lbl string) string {
			if w, ok := valMap[lbl]; ok {
				return w
			}
			return lbl
		}
		switch x := val.(type) {
		case string:
			content[fieldKey] = mapWire(x)
		case []string:
			mapped := make([]string, len(x))
			for j, l := range x {
				mapped[j] = mapWire(l)
			}
			content[fieldKey] = mapped
		}
	}
	return content
}

// BuildPermissionQuestionMeta encodes user answers into the `_meta` field of a
// `session/request_permission` selected outcome.
func BuildPermissionQuestionMeta(p *ParsedQuestion, answers []QuestionAnswer) map[string]any {
	if p == nil {
		return nil
	}
	out := map[string]any{}
	for i, q := range p.Questions {
		val := normalizedQuestionValue(q, answers, i)
		if val == nil || i >= len(p.AnswerKeys) {
			continue
		}
		if p.Source == "codex" {
			arr, ok := val.([]string)
			if !ok {
				arr = []string{val.(string)}
			}
			out[p.AnswerKeys[i]] = map[string]any{"answers": arr}
		} else {
			out[p.AnswerKeys[i]] = val
		}
	}
	if p.Source == "codex" {
		return map[string]any{"codex": map[string]any{"requestUserInput": map[string]any{"answers": out}}}
	}
	return map[string]any{"claudeCode": map[string]any{"askUserQuestion": map[string]any{"answers": out}}}
}

func firstNonEmptyStr(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

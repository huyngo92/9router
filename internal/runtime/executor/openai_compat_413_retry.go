package executor

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/MoeForge/moego/json"
)

const (
	defaultFallbackTPMLimit = 6000
	minCompactedTargetBytes = 3200
	maxCompactedTargetBytes = 64000
)

// parseMaxTokensCeilingFrom400 extracts a model's completion-token ceiling N from HTTP 400/422 errors such as:
// "`max_tokens` must be less than or equal to `16384`" or "supports at most 8192 completion tokens".
func parseMaxTokensCeilingFrom400(statusCode int, body []byte) (int, bool) {
	if (statusCode != http.StatusBadRequest && statusCode != http.StatusUnprocessableEntity) || len(body) == 0 {
		return 0, false
	}
	lower := strings.ToLower(string(body))
	if !strings.Contains(lower, "max_tokens") && !strings.Contains(lower, "max_completion_tokens") {
		return 0, false
	}
	for _, marker := range []string{
		"less than or equal to",
		"supports at most",
		"at most",
		"maximum value of",
		"maximum allowed is",
		"must not exceed",
		"<=",
	} {
		idx := strings.Index(lower, marker)
		if idx < 0 {
			continue
		}
		rest := lower[idx+len(marker):]
		start := 0
		for start < len(rest) && (rest[start] == ' ' || rest[start] == '`' || rest[start] == '\'' || rest[start] == '"' || rest[start] == ':') {
			start++
		}
		end := start
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end > start {
			if val, err := strconv.Atoi(rest[start:end]); err == nil && val >= 256 && val <= 262144 {
				return val, true
			}
		}
	}
	return 0, false
}

// clampPayloadMaxTokensFrom400 lowers max_tokens / max_completion_tokens when an upstream returns HTTP 400/422
// rejecting Claude Code's default max_tokens=32000 for exceeding the target model's completion limit (e.g. 16384 or 8192).
func clampPayloadMaxTokensFrom400(payload []byte, statusCode int, errBody []byte) ([]byte, int, bool) {
	ceiling, ok := parseMaxTokensCeilingFrom400(statusCode, errBody)
	if !ok || len(payload) == 0 {
		return nil, 0, false
	}
	var root map[string]any
	if err := json.Unmarshal(payload, &root); err != nil || root == nil {
		return nil, ceiling, false
	}
	beforeBytes, _ := json.Marshal(root)
	clampMaxTokensMap(root, ceiling)
	afterBytes, errEnc := json.Marshal(root)
	if errEnc != nil || string(afterBytes) == string(beforeBytes) {
		return nil, ceiling, false
	}
	return afterBytes, ceiling, true
}

// IsTokenLimit413Error reports whether an HTTP 413 response body indicates an upstream
// token / TPM / ITPM / context-size limit (such as Groq free-tier 6k-12k ITPM caps)
// rather than an oversized binary HTTP payload.
func IsTokenLimit413Error(statusCode int, body []byte) bool {
	if statusCode != http.StatusRequestEntityTooLarge || len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	for _, needle := range []string{
		"tokens per minute",
		"itpm",
		"tpm",
		"\"type\":\"tokens\"",
		"\"type\": \"tokens\"",
		"reduce your message size",
		"request too large for model",
		"context_length",
		"maximum context length",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// parseTPMLimitFrom413 extracts the token ceiling N from upstream HTTP 413 bodies like:
// "Request too large for model ... on input tokens per minute (ITPM): Limit 7000, Requested 30018"
func parseTPMLimitFrom413(statusCode int, body []byte) (int, bool) {
	if !IsTokenLimit413Error(statusCode, body) {
		return 0, false
	}
	lower := strings.ToLower(string(body))
	for _, marker := range []string{"limit ", "limit: ", "limit="} {
		idx := strings.Index(lower, marker)
		if idx < 0 {
			continue
		}
		rest := strings.TrimSpace(lower[idx+len(marker):])
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end > 0 {
			if val, err := strconv.Atoi(rest[:end]); err == nil && val >= 512 {
				return val, true
			}
		}
	}
	return defaultFallbackTPMLimit, true
}

// compactPayloadForTPM413 slims an OpenAI-formatted chat completions request (verbose tool
// descriptions, bloated system prompt boilerplate, older conversation turns, and oversized
// max_tokens) so that high-overhead coding agents like Claude Code (~30k tokens of tools +
// system prompt even on "/clear" + "hi") fit within strict free-tier TPM/ITPM limits (e.g. Groq 6k-8k).
func compactPayloadForTPM413(payload []byte, statusCode int, errBody []byte) ([]byte, int, bool) {
	limit, ok := parseTPMLimitFrom413(statusCode, errBody)
	if !ok || len(payload) == 0 {
		return nil, 0, false
	}

	targetBytes := int(float64(limit) * 1.75)
	if targetBytes < minCompactedTargetBytes {
		targetBytes = minCompactedTargetBytes
	}
	if targetBytes > maxCompactedTargetBytes {
		targetBytes = maxCompactedTargetBytes
	}
	// If the payload is already smaller than half the target byte budget, compacting further won't help.
	if len(payload) <= targetBytes/2 {
		return nil, limit, false
	}

	var root map[string]any
	if err := json.Unmarshal(payload, &root); err != nil || root == nil {
		return nil, limit, false
	}

	referencedTools := collectReferencedToolNames(root["messages"])

	// 1. Slim tool schemas while keeping 100% valid JSON Schema structure & property names.
	toolsBudget := targetBytes * 38 / 100
	if toolsBudget < 2400 {
		toolsBudget = 2400
	}
	toolsBytes := 0
	if rawTools, okTools := root["tools"].([]any); okTools && len(rawTools) > 0 {
		slimmed := slimOpenAITools(rawTools, 64)
		encodedTools, _ := json.Marshal(slimmed)
		if len(encodedTools) > toolsBudget {
			// Second pass: drop top-level function descriptions entirely before pruning excess tools.
			slimmed = slimOpenAITools(rawTools, 0)
			encodedTools, _ = json.Marshal(slimmed)
		}
		if len(encodedTools) > toolsBudget {
			slimmed = capOpenAIToolsByPriority(slimmed, referencedTools, toolsBudget)
			encodedTools, _ = json.Marshal(slimmed)
		}
		root["tools"] = slimmed
		toolsBytes = len(encodedTools)
	}

	// 2. Compact system/developer instructions while preserving head (identity/rules) + tail (workspace/CLAUDE.md).
	sysBudget := targetBytes * 22 / 100
	if sysBudget < 1000 {
		sysBudget = 1000
	}
	msgBudget := targetBytes - toolsBytes - sysBudget
	if msgBudget < 1600 {
		msgBudget = 1600
	}

	if rawMsgs, okMsgs := root["messages"].([]any); okMsgs && len(rawMsgs) > 0 {
		compactedMsgs := compactOpenAIMessages(rawMsgs, sysBudget, msgBudget)
		root["messages"] = compactedMsgs
	}

	// 3. Clamp max_tokens / max_completion_tokens so combined TPM providers also accept the retry.
	safeMaxOut := limit / 4
	if safeMaxOut < 512 {
		safeMaxOut = 512
	}
	if safeMaxOut > 2048 {
		safeMaxOut = 2048
	}
	clampMaxTokensMap(root, safeMaxOut)

	out, errEnc := json.Marshal(root)
	if errEnc != nil || len(out) >= len(payload) {
		return nil, limit, false
	}
	return out, limit, true
}

func clampMaxTokensMap(root map[string]any, safeMax int) {
	for _, key := range []string{"max_completion_tokens", "max_tokens"} {
		raw, exists := root[key]
		if !exists {
			continue
		}
		switch v := raw.(type) {
		case float64:
			if int(v) > safeMax {
				root[key] = safeMax
			}
		case int:
			if v > safeMax {
				root[key] = safeMax
			}
		case int64:
			if int(v) > safeMax {
				root[key] = safeMax
			}
		}
	}
}

func collectReferencedToolNames(rawMsgs any) map[string]struct{} {
	refs := map[string]struct{}{}
	msgs, ok := rawMsgs.([]any)
	if !ok {
		return refs
	}
	for _, item := range msgs {
		m, okMap := item.(map[string]any)
		if !okMap {
			continue
		}
		if name, _ := m["name"].(string); name != "" {
			refs[name] = struct{}{}
		}
		if tcs, okTC := m["tool_calls"].([]any); okTC {
			for _, tc := range tcs {
				tcMap, okM := tc.(map[string]any)
				if !okM {
					continue
				}
				if fn, okFn := tcMap["function"].(map[string]any); okFn {
					if fnName, _ := fn["name"].(string); fnName != "" {
						refs[fnName] = struct{}{}
					}
				}
			}
		}
	}
	return refs
}

func slimOpenAITools(rawTools []any, maxDescBytes int) []any {
	out := make([]any, 0, len(rawTools))
	for _, item := range rawTools {
		tMap, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		cloned := shallowCopyMap(tMap)
		if fnMap, okFn := cloned["function"].(map[string]any); okFn {
			fnClone := shallowCopyMap(fnMap)
			if maxDescBytes <= 0 {
				delete(fnClone, "description")
			} else if desc, okDesc := fnClone["description"].(string); okDesc && desc != "" {
				fnClone["description"] = summarizeFirstSentenceUTF8(desc, maxDescBytes)
			}
			if params, okParams := fnClone["parameters"].(map[string]any); okParams {
				fnClone["parameters"] = slimJSONSchemaNode(params)
			}
			cloned["function"] = fnClone
		}
		delete(cloned, "cache_control")
		out = append(out, cloned)
	}
	return out
}

// slimJSONSchemaNode recursively strips prose documentation fields from a JSON Schema object
// while preserving every property key inside "properties" so "required" references remain 100% valid.
func slimJSONSchemaNode(node map[string]any) map[string]any {
	out := make(map[string]any, len(node))
	for k, v := range node {
		switch k {
		case "description", "title", "examples", "$comment", "cache_control":
			continue
		case "properties":
			if propsMap, ok := v.(map[string]any); ok {
				newProps := make(map[string]any, len(propsMap))
				for propName, propVal := range propsMap {
					if propNode, okNode := propVal.(map[string]any); okNode {
						newProps[propName] = slimJSONSchemaNode(propNode)
					} else {
						newProps[propName] = propVal
					}
				}
				out[k] = newProps
			} else {
				out[k] = v
			}
		case "items", "additionalProperties":
			if childNode, ok := v.(map[string]any); ok {
				out[k] = slimJSONSchemaNode(childNode)
			} else {
				out[k] = v
			}
		case "anyOf", "oneOf", "allOf":
			if arr, ok := v.([]any); ok {
				newArr := make([]any, 0, len(arr))
				for _, elem := range arr {
					if elemMap, okM := elem.(map[string]any); okM {
						newArr = append(newArr, slimJSONSchemaNode(elemMap))
					} else {
						newArr = append(newArr, elem)
					}
				}
				out[k] = newArr
			} else {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	return out
}

var coreCodingToolPriority = map[string]bool{
	"Bash":         true,
	"Read":         true,
	"Edit":         true,
	"MultiEdit":    true,
	"Write":        true,
	"Glob":         true,
	"Grep":         true,
	"LS":           true,
	"Task":         true,
	"Agent":        true,
	"TodoWrite":    true,
	"NotebookEdit": true,
	"WebFetch":     true,
	"WebSearch":    true,
}

func capOpenAIToolsByPriority(tools []any, referenced map[string]struct{}, budgetBytes int) []any {
	var tier1, tier2, tier3 []any
	for _, item := range tools {
		name := extractToolName(item)
		if _, ref := referenced[name]; ref {
			tier1 = append(tier1, item)
		} else if coreCodingToolPriority[name] {
			tier2 = append(tier2, item)
		} else {
			tier3 = append(tier3, item)
		}
	}
	ordered := make([]any, 0, len(tools))
	ordered = append(ordered, tier1...)
	ordered = append(ordered, tier2...)
	ordered = append(ordered, tier3...)

	var kept []any
	used := 2
	for _, item := range ordered {
		b, err := json.Marshal(item)
		if err != nil {
			continue
		}
		_, isRef := referenced[extractToolName(item)]
		if len(kept) > 0 && !isRef && used+len(b)+1 > budgetBytes {
			continue
		}
		kept = append(kept, item)
		used += len(b) + 1
	}
	return kept
}

func extractToolName(item any) string {
	tMap, ok := item.(map[string]any)
	if !ok {
		return ""
	}
	fnMap, ok := tMap["function"].(map[string]any)
	if !ok {
		return ""
	}
	name, _ := fnMap["name"].(string)
	return name
}

func compactOpenAIMessages(rawMsgs []any, sysBudget int, msgBudget int) []any {
	var sysIdxs []int
	var convMsgs []map[string]any
	clonedAll := make([]map[string]any, 0, len(rawMsgs))

	for _, item := range rawMsgs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		c := shallowCopyMap(m)
		delete(c, "cache_control")
		role, _ := c["role"].(string)
		if role == "system" || role == "developer" {
			sysIdxs = append(sysIdxs, len(clonedAll))
		} else {
			convMsgs = append(convMsgs, c)
		}
		clonedAll = append(clonedAll, c)
	}

	// Compact system/developer messages equally within sysBudget.
	if len(sysIdxs) > 0 {
		perSys := sysBudget / len(sysIdxs)
		if perSys < 400 {
			perSys = 400
		}
		for _, idx := range sysIdxs {
			compactSingleMessageContent(clonedAll[idx], perSys)
		}
	}

	if len(convMsgs) == 0 {
		out := make([]any, 0, len(clonedAll))
		for _, m := range clonedAll {
			out = append(out, m)
		}
		return out
	}

	// Compact older conversation messages (all messages before the final 2 non-system messages).
	recentStart := len(convMsgs) - 2
	if recentStart < 0 {
		recentStart = 0
	}
	for i := 0; i < recentStart; i++ {
		compactSingleMessageContent(convMsgs[i], 360)
	}

	// Group conversation messages by user-turn boundaries so dropping oldest turns never orphans tool_calls/tool pairs.
	groups := splitIntoUserTurnGroups(convMsgs)
	for len(groups) > 1 && measureTurnGroupsBytes(groups) > msgBudget {
		groups = groups[1:]
	}

	keptConv := flattenTurnGroups(groups)
	if len(keptConv) > 0 && measureMessagesSliceBytes(keptConv) > msgBudget {
		perRecent := msgBudget / len(keptConv)
		if perRecent < 400 {
			perRecent = 400
		}
		for _, m := range keptConv {
			compactSingleMessageContent(m, perRecent)
		}
	}

	out := make([]any, 0, len(sysIdxs)+len(keptConv))
	for _, idx := range sysIdxs {
		out = append(out, clonedAll[idx])
	}
	for _, m := range keptConv {
		out = append(out, m)
	}
	return out
}

func splitIntoUserTurnGroups(msgs []map[string]any) [][]map[string]any {
	var groups [][]map[string]any
	var cur []map[string]any
	for _, m := range msgs {
		role, _ := m["role"].(string)
		if role == "user" && len(cur) > 0 {
			groups = append(groups, cur)
			cur = nil
		}
		cur = append(cur, m)
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups
}

func flattenTurnGroups(groups [][]map[string]any) []map[string]any {
	var out []map[string]any
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

func measureTurnGroupsBytes(groups [][]map[string]any) int {
	return measureMessagesSliceBytes(flattenTurnGroups(groups))
}

func measureMessagesSliceBytes(msgs []map[string]any) int {
	b, err := json.Marshal(msgs)
	if err != nil {
		return 0
	}
	return len(b)
}

func compactSingleMessageContent(msg map[string]any, maxBytes int) {
	if maxBytes < 120 {
		maxBytes = 120
	}
	switch content := msg["content"].(type) {
	case string:
		if len(content) > maxBytes {
			msg["content"] = truncateUTF8Middle(content, maxBytes, "\n...[compacted]...\n")
		}
	case []any:
		var textParts []string
		var nonTextParts []any
		totalTextBytes := 0
		for _, part := range content {
			pMap, ok := part.(map[string]any)
			if !ok {
				continue
			}
			pClone := shallowCopyMap(pMap)
			delete(pClone, "cache_control")
			pType, _ := pClone["type"].(string)
			if pType == "text" {
				txt, _ := pClone["text"].(string)
				totalTextBytes += len(txt)
				textParts = append(textParts, txt)
			} else {
				nonTextParts = append(nonTextParts, pClone)
			}
		}
		if len(nonTextParts) == 0 && len(textParts) > 0 {
			joined := strings.Join(textParts, "\n")
			if len(joined) > maxBytes {
				joined = truncateUTF8Middle(joined, maxBytes, "\n...[compacted]...\n")
			}
			msg["content"] = joined
		} else if totalTextBytes > maxBytes && len(textParts) > 0 {
			joined := truncateUTF8Middle(strings.Join(textParts, "\n"), maxBytes, "\n...[compacted]...\n")
			rebuilt := make([]any, 0, 1+len(nonTextParts))
			rebuilt = append(rebuilt, map[string]any{"type": "text", "text": joined})
			rebuilt = append(rebuilt, nonTextParts...)
			msg["content"] = rebuilt
		} else if len(nonTextParts) > 0 {
			rebuilt := make([]any, 0, len(textParts)+len(nonTextParts))
			for _, t := range textParts {
				rebuilt = append(rebuilt, map[string]any{"type": "text", "text": t})
			}
			rebuilt = append(rebuilt, nonTextParts...)
			msg["content"] = rebuilt
		}
	}
}

func summarizeFirstSentenceUTF8(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if dot := strings.Index(s, ". "); dot > 0 && dot <= maxBytes {
		return s[:dot+1]
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}

func truncateUTF8Middle(s string, maxBytes int, marker string) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= len(marker)+32 {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	avail := maxBytes - len(marker)
	headBytes := avail * 60 / 100
	tailBytes := avail - headBytes

	for headBytes > 0 && !utf8.RuneStart(s[headBytes]) {
		headBytes--
	}
	tailStart := len(s) - tailBytes
	for tailStart < len(s) && !utf8.RuneStart(s[tailStart]) {
		tailStart++
	}
	if headBytes >= tailStart {
		return s
	}
	return s[:headBytes] + marker + s[tailStart:]
}

func shallowCopyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

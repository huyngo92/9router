package onehubopt

import (
	"fmt"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/MoeForge/moego/regexp"
)

var ansiRegexp = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// CompressText applies RTK + Headroom lossless/safe compression to bulky tool output text.
// Strips ANSI escape codes, collapses carriage-return spinner overwrites, deduplicates
// repeated lines, and trims oversized dumps while preserving head + tail context.
func CompressText(text string, cfg RTKConfig) (string, int) {
	origLen := len(text)
	if origLen < cfg.MinChars {
		return text, 0
	}
	out := text
	if cfg.StripANSI {
		out = ansiRegexp.ReplaceAllString(out, "")
	}
	out = strings.ReplaceAll(out, "\r\n", "\n")

	lines := strings.Split(out, "\n")
	cleaned := make([]string, 0, len(lines))
	blankRun := 0
	prevLine := ""
	dupRun := 0

	flushDup := func() {
		if dupRun > 0 {
			cleaned = append(cleaned, fmt.Sprintf("... [repeated %d more times]", dupRun))
			dupRun = 0
		}
	}

	for _, line := range lines {
		// Collapse CLI progress-bar / spinner carriage-return overwrites ("10%\r20%\r100%" -> "100%").
		if strings.ContainsRune(line, '\r') {
			parts := strings.Split(line, "\r")
			for idx := len(parts) - 1; idx >= 0; idx-- {
				if s := strings.TrimRight(parts[idx], " \t"); s != "" {
					line = s
					break
				}
			}
		}
		trimmedRight := strings.TrimRight(line, " \t")
		if trimmedRight == "" {
			blankRun++
			if blankRun <= 1 && dupRun == 0 {
				cleaned = append(cleaned, "")
			}
			continue
		}
		blankRun = 0
		if cfg.DedupeLines && trimmedRight == prevLine && len(trimmedRight) > 0 {
			// Drop trailing blank line that sat between identical lines.
			if len(cleaned) > 0 && cleaned[cleanedLen(cleaned)-1] == "" {
				cleaned = cleaned[:cleanedLen(cleaned)-1]
			}
			dupRun++
			continue
		}
		flushDup()
		cleaned = append(cleaned, trimmedRight)
		prevLine = trimmedRight
	}
	flushDup()
	out = strings.Join(cleaned, "\n")

	// Safely trim excessive terminal/file dumps while keeping both head and tail context.
	if cfg.MaxChars > 0 && len(out) > cfg.MaxChars {
		headLen := (cfg.MaxChars * 6) / 10
		tailLen := cfg.MaxChars - headLen - 64
		if tailLen < 200 {
			tailLen = 200
		}
		if headLen+tailLen < len(out) {
			omitted := len(out) - headLen - tailLen
			out = out[:headLen] + fmt.Sprintf("\n... [RTK compressed: %d chars omitted] ...\n", omitted) + out[len(out)-tailLen:]
		}
	}

	saved := origLen - len(out)
	if saved <= 0 {
		return text, 0
	}
	return out, saved
}

func cleanedLen(s []string) int { return len(s) }

// ApplyRTKToPayload compresses bulky tool_result / tool / function_call_output items
// inside OpenAI Chat, Anthropic Messages, and OpenAI Responses JSON payloads.
// Mutates via *ojson.Doc and returns (changed, savedTokensEstimate).
func ApplyRTKToPayload(doc *ojson.Doc, cfg RTKConfig) (bool, int64) {
	if !cfg.Enabled || doc == nil {
		return false, 0
	}
	totalSavedChars := 0

	// 1. OpenAI Chat & Anthropic Messages: messages[]
	if msgs := doc.Get("messages"); msgs.IsArray() {
		for i, msg := range msgs.Array() {
			role := strings.ToLower(strings.TrimSpace(msg.Get("role").String()))
			if role == "tool" {
				content := msg.Get("content")
				if content.Type == ojson.String {
					next, saved := CompressText(content.String(), cfg)
					if saved > 0 {
						if errSet := doc.Set(fmt.Sprintf("messages.%d.content", i), next); errSet == nil {
							totalSavedChars += saved
						}
					}
				}
				continue
			}
			content := msg.Get("content")
			if !content.IsArray() {
				continue
			}
			for j, block := range content.Array() {
				if strings.ToLower(strings.TrimSpace(block.Get("type").String())) != "tool_result" {
					continue
				}
				bc := block.Get("content")
				if bc.Type == ojson.String {
					next, saved := CompressText(bc.String(), cfg)
					if saved > 0 {
						if errSet := doc.Set(fmt.Sprintf("messages.%d.content.%d.content", i, j), next); errSet == nil {
							totalSavedChars += saved
						}
					}
				} else if bc.IsArray() {
					for k, sub := range bc.Array() {
						if strings.ToLower(strings.TrimSpace(sub.Get("type").String())) == "text" {
							next, saved := CompressText(sub.Get("text").String(), cfg)
							if saved > 0 {
								if errSet := doc.Set(fmt.Sprintf("messages.%d.content.%d.content.%d.text", i, j, k), next); errSet == nil {
									totalSavedChars += saved
								}
							}
						}
					}
				}
			}
		}
	}

	// 2. OpenAI Responses / Codex CLI: input[] items with type == "function_call_output"
	if input := doc.Get("input"); input.IsArray() {
		for i, item := range input.Array() {
			if strings.ToLower(strings.TrimSpace(item.Get("type").String())) != "function_call_output" {
				continue
			}
			outField := item.Get("output")
			if outField.Type == ojson.String {
				next, saved := CompressText(outField.String(), cfg)
				if saved > 0 {
					if errSet := doc.Set(fmt.Sprintf("input.%d.output", i), next); errSet == nil {
						totalSavedChars += saved
					}
				}
			} else if outField.IsArray() {
				for j, sub := range outField.Array() {
					if sub.Get("text").Type == ojson.String {
						next, saved := CompressText(sub.Get("text").String(), cfg)
						if saved > 0 {
							if errSet := doc.Set(fmt.Sprintf("input.%d.output.%d.text", i, j), next); errSet == nil {
								totalSavedChars += saved
							}
						}
					}
				}
			}
		}
	}

	if totalSavedChars <= 0 {
		return false, 0
	}
	// ~4 characters per token heuristic for savings accounting.
	savedTokens := int64(totalSavedChars / 4)
	if savedTokens < 1 {
		savedTokens = 1
	}
	return true, savedTokens
}

// ApplyAnthropicPromptCache attaches an ephemeral cache_control breakpoint to long system prompts
// on /v1/messages requests when none is present yet.
func ApplyAnthropicPromptCache(doc *ojson.Doc, cfg PromptCacheConfig) bool {
	if !cfg.AutoAnthropicCacheControl || doc == nil {
		return false
	}
	sys := doc.Get("system")
	if !sys.Exists() {
		return false
	}
	if sys.Type == ojson.String {
		text := sys.String()
		if len(text) < cfg.MinSystemChars {
			return false
		}
		blocks := []map[string]any{
			{
				"type":          "text",
				"text":          text,
				"cache_control": map[string]string{"type": "ephemeral"},
			},
		}
		return doc.Set("system", blocks) == nil
	}
	if sys.IsArray() {
		items := sys.Array()
		if len(items) == 0 {
			return false
		}
		totalLen := 0
		for _, item := range items {
			if item.Get("cache_control").Exists() {
				return false
			}
			totalLen += len(item.Get("text").String())
		}
		if totalLen < cfg.MinSystemChars {
			return false
		}
		lastPath := fmt.Sprintf("system.%d.cache_control", len(items)-1)
		return doc.Set(lastPath, map[string]string{"type": "ephemeral"}) == nil
	}
	return false
}

// CompactOversizedHistoryMedia strips bulky base64 images/documents from older conversation turns
// when the serialized request payload exceeds targetBytes, while preserving the most recent 2 turns
// intact so active screenshot/vision prompts continue working normally.
func CompactOversizedHistoryMedia(doc *ojson.Doc, rawLen int, targetBytes int) (bool, int64) {
	if doc == nil || targetBytes <= 0 || rawLen <= targetBytes {
		return false, 0
	}
	msgs := doc.Get("messages")
	if !msgs.IsArray() {
		return false, 0
	}
	arr := msgs.Array()
	if len(arr) <= 2 {
		return false, 0
	}

	const minBase64BlockChars = 8192
	const omittedPlaceholder = "[ONEhub: older image/attachment omitted to prevent payload overflow]"

	savedBytes := 0
	changed := false
	cutoff := len(arr) - 2

	replaceIfBulkyMedia := func(block ojson.Result, path string) bool {
		bType := strings.ToLower(strings.TrimSpace(block.Get("type").String()))
		switch bType {
		case "image", "document":
			dataStr := block.Get("source.data").String()
			if len(dataStr) >= minBase64BlockChars {
				if doc.Set(path, map[string]string{"type": "text", "text": omittedPlaceholder}) == nil {
					savedBytes += len(dataStr)
					return true
				}
			}
		case "image_url", "input_image":
			urlStr := block.Get("image_url.url").String()
			if urlStr == "" {
				urlStr = block.Get("image_url").String()
			}
			if strings.HasPrefix(urlStr, "data:") && len(urlStr) >= minBase64BlockChars {
				if doc.Set(path, map[string]string{"type": "text", "text": omittedPlaceholder}) == nil {
					savedBytes += len(urlStr)
					return true
				}
			}
		}
		return false
	}

	for i := 0; i < cutoff && (rawLen-savedBytes) > targetBytes; i++ {
		content := arr[i].Get("content")
		if !content.IsArray() {
			continue
		}
		for j, block := range content.Array() {
			if (rawLen - savedBytes) <= targetBytes {
				break
			}
			blockPath := fmt.Sprintf("messages.%d.content.%d", i, j)
			if replaceIfBulkyMedia(block, blockPath) {
				changed = true
				continue
			}
			// Also inspect nested tool_result content arrays in Anthropic /v1/messages
			if strings.ToLower(strings.TrimSpace(block.Get("type").String())) == "tool_result" {
				nested := block.Get("content")
				if nested.IsArray() {
					for k, sub := range nested.Array() {
						if (rawLen - savedBytes) <= targetBytes {
							break
						}
						subPath := fmt.Sprintf("messages.%d.content.%d.content.%d", i, j, k)
						if replaceIfBulkyMedia(sub, subPath) {
							changed = true
						}
					}
				}
			}
		}
	}

	if !changed || savedBytes <= 0 {
		return false, 0
	}
	return true, int64(savedBytes / 4)
}

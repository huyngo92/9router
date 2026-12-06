package executor

import (
	"strconv"
	"strings"

	"github.com/MoeForge/moego/ojson"
)

const (
	openAICompatCloudSDKUserAgent = "OpenAI/Python 1.58.1"
	openAICompatBrowserFallbackUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	minAffordableRetryTokens      = 256
	affordableSafetyMargin        = 64
)

// isCloudflareProtectedOpenAICompatHost reports whether host belongs to a public cloud AI gateway
// fronted by Cloudflare WAF (such as Groq, Cerebras, OpenRouter, Together, Fireworks, Mistral, SambaNova)
// that blocks CLI/Go User-Agents from datacenter IPs (e.g. Render/AWS) with HTTP 403 error code: 1010.
func isCloudflareProtectedOpenAICompatHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if colon := strings.IndexByte(h, ':'); colon > 0 {
		h = h[:colon]
	}
	for _, suffix := range []string{
		"groq.com",
		"cerebras.ai",
		"openrouter.ai",
		"together.xyz",
		"fireworks.ai",
		"sambanova.ai",
		"mistral.ai",
		"deepseek.com",
	} {
		if h == suffix || strings.HasSuffix(h, "."+suffix) {
			return true
		}
	}
	return false
}

// isCloudflare1010Block detects Cloudflare's HTTP 403 "error code: 1010" User-Agent signature ban.
func isCloudflare1010Block(statusCode int, body []byte) bool {
	if statusCode != 403 || len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "error code: 1010") || strings.Contains(lower, "1010") && strings.Contains(lower, "cloudflare")
}

// parseAffordableTokensFrom402 extracts N from upstream 402 error bodies such as:
// "You requested up to 32000 tokens, but can only afford 2411."
func parseAffordableTokensFrom402(body []byte) (int, bool) {
	if len(body) == 0 {
		return 0, false
	}
	lower := strings.ToLower(string(body))
	const marker = "can only afford "
	idx := strings.Index(lower, marker)
	if idx < 0 {
		return 0, false
	}
	rest := strings.TrimSpace(lower[idx+len(marker):])
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	val, err := strconv.Atoi(rest[:end])
	if err != nil || val <= 0 {
		return 0, false
	}
	return val, true
}

// clampPayloadMaxTokensFrom402 lowers max_tokens / max_completion_tokens inside an OpenAI chat payload
// when an upstream 402 response reports that fewer tokens are still affordable (>= 256 tokens).
func clampPayloadMaxTokensFrom402(payload []byte, errBody []byte) ([]byte, int, bool) {
	afforded, ok := parseAffordableTokensFrom402(errBody)
	if !ok || afforded < minAffordableRetryTokens {
		return nil, afforded, false
	}
	safeMax := afforded - affordableSafetyMargin
	if safeMax < minAffordableRetryTokens {
		safeMax = minAffordableRetryTokens
	}

	hasMT := ojson.GetBytes(payload, "max_tokens").Exists()
	hasMCT := ojson.GetBytes(payload, "max_completion_tokens").Exists()
	curMax := 0
	if hasMCT {
		curMax = int(ojson.GetBytes(payload, "max_completion_tokens").Int())
	} else if hasMT {
		curMax = int(ojson.GetBytes(payload, "max_tokens").Int())
	}
	if curMax > 0 && curMax <= safeMax {
		return nil, afforded, false
	}

	field := "max_tokens"
	if hasMCT && !hasMT {
		field = "max_completion_tokens"
	}
	updated, err := ojson.SetBytes(payload, field, safeMax)
	if err != nil {
		return nil, afforded, false
	}
	return updated, safeMax, true
}

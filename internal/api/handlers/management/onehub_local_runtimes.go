package management

import (
	"context"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
)

type localRuntimeTarget struct {
	ID        string
	Name      string
	Addr      string
	BaseURL   string
	ProbePath string
	AltPath   string
	Hint      string
}

var defaultLocalRuntimes = []localRuntimeTarget{
	{
		ID:        "ollama",
		Name:      "Ollama (Local)",
		Addr:      "127.0.0.1:11434",
		BaseURL:   "http://127.0.0.1:11434/v1",
		ProbePath: "http://127.0.0.1:11434/v1/models",
		AltPath:   "http://127.0.0.1:11434/api/tags",
		Hint:      "ollama serve · cổng 11434",
	},
	{
		ID:        "lmstudio",
		Name:      "LM Studio",
		Addr:      "127.0.0.1:1234",
		BaseURL:   "http://127.0.0.1:1234/v1",
		ProbePath: "http://127.0.0.1:1234/v1/models",
		Hint:      "LM Studio Local Server · cổng 1234",
	},
	{
		ID:        "llamacpp",
		Name:      "llama.cpp (llama-server)",
		Addr:      "127.0.0.1:8080",
		BaseURL:   "http://127.0.0.1:8080/v1",
		ProbePath: "http://127.0.0.1:8080/v1/models",
		Hint:      "llama-server --port 8080",
	},
	{
		ID:        "vllm",
		Name:      "vLLM / SGLang",
		Addr:      "127.0.0.1:8000",
		BaseURL:   "http://127.0.0.1:8000/v1",
		ProbePath: "http://127.0.0.1:8000/v1/models",
		Hint:      "vllm serve · cổng 8000",
	},
}

type localRuntimeStatus struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	BaseURL   string   `json:"base_url"`
	Hint      string   `json:"hint"`
	Online    bool     `json:"online"`
	LatencyMs int64    `json:"latency_ms,omitempty"`
	Models    []string `json:"models"`
}

// ScanOneHubLocalRuntimes probes standard local LLM ports on loopback (Ollama, LM Studio,
// llama.cpp, vLLM) in parallel so users can add local models in one click.
func (h *Handler) ScanOneHubLocalRuntimes(c *gin.Context) {
	ctx := c.Request.Context()
	results := make([]localRuntimeStatus, len(defaultLocalRuntimes))
	var wg sync.WaitGroup
	for i, target := range defaultLocalRuntimes {
		wg.Add(1)
		go func(idx int, t localRuntimeTarget) {
			defer wg.Done()
			results[idx] = probeLocalRuntime(ctx, t)
		}(i, target)
	}
	wg.Wait()
	c.JSON(http.StatusOK, gin.H{"runtimes": results})
}

func probeLocalRuntime(ctx context.Context, t localRuntimeTarget) localRuntimeStatus {
	res := localRuntimeStatus{
		ID:      t.ID,
		Name:    t.Name,
		BaseURL: t.BaseURL,
		Hint:    t.Hint,
		Models:  []string{},
	}
	start := time.Now()
	dialer := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, errDial := dialer.DialContext(ctx, "tcp", t.Addr)
	if errDial != nil {
		return res
	}
	_ = conn.Close()

	models, ok := fetchLocalModelsEndpoint(ctx, t.ProbePath)
	if !ok && t.AltPath != "" {
		models, ok = fetchLocalModelsEndpoint(ctx, t.AltPath)
	}
	if !ok {
		return res
	}
	res.Online = true
	res.LatencyMs = time.Since(start).Milliseconds()
	if res.LatencyMs < 1 {
		res.LatencyMs = 1
	}
	res.Models = models
	return res
}

func fetchLocalModelsEndpoint(ctx context.Context, endpoint string) ([]string, bool) {
	req, errReq := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if errReq != nil {
		return nil, false
	}
	resp, errDo := http.DefaultClient.Do(req)
	if errDo != nil {
		return nil, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}
	body, errRead := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if errRead != nil || !ojson.ValidBytes(body) {
		return nil, false
	}
	raw := string(body)
	seen := map[string]struct{}{}
	out := make([]string, 0)
	add := func(id string) {
		id = strings.TrimPrefix(strings.TrimSpace(id), "models/")
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if dataArr := ojson.Get(raw, "data"); dataArr.IsArray() {
		for _, item := range dataArr.Array() {
			add(firstNonEmptyText(item.Get("id").String(), item.Get("name").String()))
		}
	}
	if modelsArr := ojson.Get(raw, "models"); modelsArr.IsArray() {
		for _, item := range modelsArr.Array() {
			add(firstNonEmptyText(item.Get("name").String(), item.Get("model").String(), item.Get("id").String()))
		}
	}
	sort.Strings(out)
	return out, true
}

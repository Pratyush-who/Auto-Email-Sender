package hire

import (
	"log/slog"
	"sync"
	"time"

	"emailauto-server/internal/llm"
)

// NewGeminiProvider returns one cached Gemini client per model name, so each keeps its own rate limiter.
func NewGeminiProvider(apiKey string, rpm int, timeout time.Duration, logger *slog.Logger) LLMProvider {
	var mu sync.Mutex
	clients := map[string]llm.Client{}
	// Scoring batches and resume reading are slower than the short default timeout.
	timeout = max(timeout, 90*time.Second)

	return func(model string) llm.Client {
		if apiKey == "" {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if c, ok := clients[model]; ok {
			return c
		}
		c := llm.NewGeminiClient(llm.GeminiConfig{APIKey: apiKey, Model: model, RPM: rpm, Timeout: timeout, Logger: logger})
		clients[model] = c
		return c
	}
}

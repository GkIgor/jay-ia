package llm

import (
	"fmt"

	"github.com/GkIgor/jay-ia/internal/chatgpt"
)

func NewClient(cfg Config) (Client, error) {
	switch cfg.Provider {
	case "gemini":
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("api key is required for provider gemini")
		}
		return NewGeminiClient(cfg.APIKey)
	case "openrouter":
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("api key is required for provider openrouter")
		}
		model := cfg.Model
		if model == "" {
			model = "google/gemini-2.5-flash"
		}
		return NewOpenRouterClient(cfg.APIKey, model)
	case "mock":
		return NewMockClient(), nil
	case "chatgpt":
		session, err := chatgpt.NewManager()
		if err != nil {
			return nil, err
		}
		return NewChatGPTClient(cfg.Model, session.AccessToken, nil), nil
	default:
		return nil, fmt.Errorf("unknown llm provider: %s", cfg.Provider)
	}
}

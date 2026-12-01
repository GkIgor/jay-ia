package llm

import (
	"context"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/tools"
)

type MockClient struct {
	ResponseFn func(history []Message) (*Response, error)
}

func NewMockClient() *MockClient {
	return &MockClient{}
}

func (m *MockClient) GenerateContent(ctx context.Context, history []Message, availableTools []tools.Definition) (*Response, error) {
	if m.ResponseFn != nil {
		return m.ResponseFn(history)
	}

	if len(history) > 0 {
		lastMsg := history[len(history)-1]
		if len(lastMsg.Parts) > 0 && lastMsg.Parts[0].Text != "" {
			text := strings.ToLower(lastMsg.Parts[0].Text)

			if (strings.Contains(text, "escreva") || strings.Contains(text, "crie") || strings.Contains(text, "arquivo")) && strings.Contains(text, "nota.txt") {

				hasResult := false
				for _, msg := range history {
					if msg.Role == RoleFunction {
						hasResult = true
						break
					}
				}

				if !hasResult {

					return &Response{
						FunctionCalls: []FunctionCall{
							{
								Name: "fs.write_file",
								Args: map[string]any{
									"path":    "nota.txt",
									"content": "Aprovado",
								},
							},
						},
					}, nil
				} else {

					return &Response{
						Text: "Arquivo 'nota.txt' criado com sucesso com o texto 'Aprovado'.",
					}, nil
				}
			}
		}
	}

	return &Response{Text: "Mock Response"}, nil
}

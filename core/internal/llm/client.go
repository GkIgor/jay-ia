package llm

import (
	"context"

	"github.com/GkIgor/jay-ia/core/internal/tools"
)

type Role string

const (
	RoleUser     Role = "user"
	RoleModel    Role = "model"
	RoleFunction Role = "function"
)

type FunctionCall struct {
	ID       string                 `json:"id,omitempty"`
	Name     string                 `json:"name"`
	Args     map[string]interface{} `json:"args"`
	Metadata map[string]string      `json:"metadata,omitempty"`
}

type FunctionResponse struct {
	ID       string      `json:"id,omitempty"`
	Name     string      `json:"name"`
	Response interface{} `json:"response"`
}

type Part struct {
	Text         string            `json:"text,omitempty"`
	FunctionCall *FunctionCall     `json:"function_call,omitempty"`
	FunctionResp *FunctionResponse `json:"function_resp,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

type Message struct {
	Role  Role   `json:"role"`
	Parts []Part `json:"parts"`
}

type Response struct {
	Text          string         `json:"text,omitempty"`
	FunctionCalls []FunctionCall `json:"function_calls,omitempty"`
}

type Client interface {
	GenerateContent(ctx context.Context, history []Message, availableTools []tools.Definition) (*Response, error)
}

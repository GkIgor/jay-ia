package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/tools"
)

const fixtureOutputKey = "chatgpt_fixture_output"

// FixtureSession keeps the two requests on the same authorized session and model.
func (c *ChatGPTClient) FixtureSession(ctx context.Context) (Client, error) {
	access, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	bounded := *c
	bounded.fixture = true
	bounded.accessToken = func(context.Context) (string, error) { return access, nil }
	return &bounded, nil
}

func (c *ChatGPTClient) responsePayload(history []Message, definitions []tools.Definition) ([]byte, error) {
	request := struct {
		Model      string   `json:"model"`
		Input      []any    `json:"input"`
		Store      bool     `json:"store"`
		Stream     bool     `json:"stream"`
		Tools      []any    `json:"tools,omitempty"`
		ToolChoice string   `json:"tool_choice,omitempty"`
		Parallel   *bool    `json:"parallel_tool_calls,omitempty"`
		Include    []string `json:"include,omitempty"`
	}{Model: c.model, Input: make([]any, 0, len(history)), Stream: true}
	var replay []any
	if c.fixture {
		if len(definitions) != 1 || !tools.IsReadOnlyFixture(definitions[0]) {
			return nil, errors.New("ChatGPT fixture has no authorized definition")
		}
		parallel := false
		request.Parallel = &parallel
		request.ToolChoice = "required"
		request.Include = []string{"reasoning.encrypted_content"}
		request.Tools = []any{fixtureNamespace(definitions[0])}
		if len(history) >= 2 && history[len(history)-1].Role == RoleFunction {
			var err error
			replay, err = fixtureContinuation(history[len(history)-2], history[len(history)-1])
			if err != nil {
				return nil, err
			}
			history = history[:len(history)-2]
			request.ToolChoice = "none"
		}
	}
	for _, entry := range history {
		input, err := chatGPTTextTurn(entry)
		if err != nil {
			return nil, err
		}
		request.Input = append(request.Input, input)
	}
	request.Input = append(request.Input, replay...)
	return json.Marshal(request)
}

func chatGPTTextTurn(entry Message) (responseInput, error) {
	role := "user"
	switch entry.Role {
	case RoleUser:
	case RoleModel:
		role = "assistant"
	default:
		return responseInput{}, errors.New("chatgpt provider supports text conversation turns only")
	}
	var text []string
	for _, part := range entry.Parts {
		if part.FunctionCall != nil || part.FunctionResp != nil {
			return responseInput{}, errors.New("ChatGPT provider received unsupported function history")
		}
		text = append(text, part.Text)
	}
	return responseInput{Role: role, Content: strings.Join(text, "\n")}, nil
}

func fixtureNamespace(definition tools.Definition) map[string]any {
	return map[string]any{
		"type": "namespace", "name": tools.ReadOnlyFixtureNamespace, "description": "Jay synthetic acceptance fixture.",
		"tools": []any{map[string]any{
			"type": "function", "name": tools.ReadOnlyFixtureFunction, "description": definition.Description,
			"strict": true, "parameters": map[string]any{
				"type": "object", "properties": map[string]any{}, "required": []string{}, "additionalProperties": false,
			},
		}},
	}
}

func ValidFixtureCallID(id string) bool {
	return strings.HasPrefix(id, "call_") && len(id) > len("call_") && len(id) <= 128 &&
		strings.IndexFunc(id, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
		}) == -1
}

func completedFixtureCalls(output []json.RawMessage, fixture bool) ([]FunctionCall, error) {
	var calls []FunctionCall
	for _, item := range output {
		var data struct {
			Type, Name, Namespace, Arguments, Status string
			CallID                                   string `json:"call_id"`
		}
		if err := json.Unmarshal(item, &data); err != nil {
			return nil, errors.New("invalid ChatGPT output item")
		}
		switch data.Type {
		case "reasoning", "message":
			continue
		case "function_call":
			if !fixture || len(calls) != 0 || data.Namespace != tools.ReadOnlyFixtureNamespace ||
				data.Name != tools.ReadOnlyFixtureFunction || !ValidFixtureCallID(data.CallID) ||
				(data.Status != "" && data.Status != "completed") {
				return nil, errors.New("ChatGPT returned an unexpected function call")
			}
			var args map[string]any
			if json.Unmarshal([]byte(data.Arguments), &args) != nil || args == nil || len(args) != 0 {
				return nil, errors.New("ChatGPT fixture arguments must be an empty object")
			}
			calls = append(calls, FunctionCall{ID: data.CallID, Name: tools.ReadOnlyFixtureName, Args: args})
		default:
			if fixture {
				return nil, errors.New("ChatGPT fixture received an unsupported output item")
			}
		}
	}
	if len(calls) > 0 {
		raw, err := json.Marshal(output)
		if err != nil {
			return nil, errors.New("ChatGPT function-call items could not be recorded")
		}
		calls[0].Metadata = map[string]string{fixtureOutputKey: string(raw)}
	}
	return calls, nil
}

func fixtureContinuation(callTurn, resultTurn Message) ([]any, error) {
	if callTurn.Role != RoleModel || resultTurn.Role != RoleFunction || len(callTurn.Parts) != 1 || len(resultTurn.Parts) != 1 {
		return nil, errors.New("invalid ChatGPT fixture continuation")
	}
	call, result := callTurn.Parts[0].FunctionCall, resultTurn.Parts[0].FunctionResp
	if call == nil || result == nil || result.ID != call.ID || result.Name != call.Name || !ValidFixtureCallID(call.ID) {
		return nil, errors.New("ChatGPT fixture output did not match its call")
	}
	marker, ok := result.Response.(string)
	if !ok || !tools.ValidFixtureMarker(marker) {
		return nil, errors.New("invalid native fixture result")
	}
	var output []json.RawMessage
	if err := json.Unmarshal([]byte(call.Metadata[fixtureOutputKey]), &output); err != nil {
		return nil, errors.New("missing ChatGPT fixture replay items")
	}
	verified, err := completedFixtureCalls(output, true)
	if err != nil || len(verified) != 1 || verified[0].ID != call.ID || verified[0].Name != call.Name {
		return nil, errors.New("ChatGPT fixture replay did not match its call")
	}
	items := make([]any, 0, len(output)+1)
	for _, item := range output {
		items = append(items, item)
	}
	items = append(items, map[string]string{"type": "function_call_output", "call_id": call.ID, "output": marker})
	return items, nil
}

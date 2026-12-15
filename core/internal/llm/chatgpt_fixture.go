package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/tools"
)

const (
	fixtureOutputKey       = "chatgpt_fixture_output"
	maxFixtureReplayBytes  = 64 << 10
	maxFixtureRequestBytes = 256 << 10
)

// FixtureSession keeps one run on the same authorized session and model.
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

	legacy := false
	if c.fixture {
		request.Include = []string{"reasoning.encrypted_content"}
	}
	if c.fixture && len(definitions) != 0 {
		readTools := definitions
		feedback := len(definitions) > 0 && definitions[len(definitions)-1].Name == tools.SuggestionName
		if feedback {
			readTools = definitions[:len(definitions)-1]
		}
		legacy = !feedback && len(readTools) == 1 && readTools[0].Name == tools.ReadOnlyFixtureName
		project := len(readTools) == 2 && readTools[0].Name == tools.FixtureLookupName &&
			readTools[1].Name == tools.FixturePendingName
		if !legacy && !project && (!feedback || len(readTools) != 0) {
			return nil, errors.New("ChatGPT fixture has no authorized definitions")
		}

		for _, definition := range readTools {
			if !tools.IsReadOnlyFixture(definition) {
				return nil, errors.New("ChatGPT fixture has an invalid definition")
			}
		}

		parallel := false
		request.Parallel = &parallel
		request.ToolChoice = "auto"
		if len(readTools) != 0 {
			request.Tools = []any{fixtureNamespace(readTools)}
		}
		if feedback {
			request.Tools = append(request.Tools, suggestionNamespace(definitions[len(definitions)-1]))
		}
		if legacy {
			request.ToolChoice = "required"
		}
	}

	replayed := false
	for i := 0; i < len(history); i++ {
		entry := history[i]
		if c.fixture && entry.Role == RoleModel && len(entry.Parts) == 1 && entry.Parts[0].FunctionCall != nil {
			if i+1 == len(history) {
				return nil, errors.New("missing ChatGPT fixture result turn")
			}
			items, err := fixtureContinuation(entry, history[i+1])
			if err != nil {
				return nil, err
			}
			request.Input = append(request.Input, items...)
			replayed = true
			if legacy {
				request.ToolChoice = "none"
			}
			i++
			continue
		}

		input, err := chatGPTTextTurn(entry)
		if err != nil {
			return nil, err
		}
		request.Input = append(request.Input, input)
	}

	if c.fixture && len(request.Tools) == 0 {
		if !replayed {
			return nil, errors.New("ChatGPT fixture has no authorized definitions")
		}
		request.ToolChoice = "none"
	}

	payload, err := json.Marshal(request)
	if c.fixture && len(payload) > maxFixtureRequestBytes {
		return nil, errors.New("ChatGPT fixture context exceeded 256 KiB")
	}
	return payload, err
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

func fixtureNamespace(definitions []tools.Definition) map[string]any {
	functions := make([]any, 0, len(definitions))
	for _, definition := range definitions {
		_, function, parameter := tools.FixtureIdentity(definition.Name)
		props := map[string]any{}
		required := []string{}
		if parameter != "" {
			props[parameter] = map[string]string{"type": "string"}
			required = append(required, parameter)
		}

		functions = append(functions, map[string]any{
			"type": "function", "name": function, "description": definition.Description,
			"strict": true, "parameters": map[string]any{
				"type": "object", "properties": props, "required": required, "additionalProperties": false,
			},
		})
	}
	return map[string]any{
		"type": "namespace", "name": tools.ReadOnlyFixtureNamespace, "description": "Jay synthetic acceptance fixtures.",
		"tools": functions,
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
			name := data.Namespace + "." + data.Name
			if !fixture || len(calls) != 0 || (data.Namespace != tools.ReadOnlyFixtureNamespace && name != tools.SuggestionName) ||
				!ValidFixtureCallID(data.CallID) ||
				(data.Status != "" && data.Status != "completed") {
				return nil, errors.New("ChatGPT returned an unexpected function call")
			}

			args, ok := decodeFixtureArguments(name, data.Arguments)
			if !ok {
				return nil, errors.New("ChatGPT returned invalid fixture arguments")
			}
			calls = append(calls, FunctionCall{ID: data.CallID, Name: name, Args: args})
		default:
			if fixture {
				return nil, errors.New("ChatGPT fixture received an unsupported output item")
			}
		}
	}

	if len(calls) > 0 {
		raw, err := json.Marshal(output)
		if err != nil || len(raw) > maxFixtureReplayBytes {
			return nil, errors.New("ChatGPT fixture replay exceeded its output limit")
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

	value, ok := result.Response.(string)
	argument, valid := tools.FixtureArgument(call.Name, call.Args)
	if !ok || (!valid && call.Name != tools.SuggestionName) || !validFixtureWireOutput(call.Name, argument, value) {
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
	verifiedArgument, _ := tools.FixtureArgument(verified[0].Name, verified[0].Args)
	if verifiedArgument != argument || (call.Name == tools.SuggestionName && !maps.Equal(verified[0].Args, call.Args)) {
		return nil, errors.New("ChatGPT fixture replay arguments did not match")
	}

	items := make([]any, 0, len(output)+1)
	for _, item := range output {
		items = append(items, item)
	}
	items = append(items, map[string]string{"type": "function_call_output", "call_id": call.ID, "output": value})
	return items, nil
}

// Reading tokens rejects duplicate keys before they can collapse into a map.
func decodeFixtureArguments(name, raw string) (map[string]any, bool) {
	if len(raw) > 256 {
		return nil, false
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}

	args := make(map[string]any)
	maxFields := 1
	if name == tools.SuggestionName {
		maxFields = 4
	}

	for decoder.More() {
		if len(args) == maxFields {
			return nil, false
		}
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok {
			return nil, false
		}
		value, err := decoder.Token()
		text, ok := value.(string)
		if _, exists := args[key]; err != nil || !ok || exists {
			return nil, false
		}
		args[key] = text
	}

	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}

	if name == tools.SuggestionName {
		return args, true
	}
	_, valid := tools.FixtureArgument(name, args)
	return args, valid
}

func validFixtureWireOutput(name, argument, value string) bool {
	if len(value) > 256 {
		return false
	}

	var output any = value
	switch name {
	case tools.SuggestionName:
		for _, status := range []string{tools.SuggestionRecorded, tools.SuggestionDuplicate, tools.SuggestionUnavailable} {
			if value == tools.SuggestionOutput(status) {
				return true
			}
		}
		return false
	case tools.FixtureLookupName:
		var project tools.FixtureProject
		if json.Unmarshal([]byte(value), &project) != nil {
			return false
		}
		output = project
	case tools.FixturePendingName:
		var pending tools.FixturePendingItem
		if json.Unmarshal([]byte(value), &pending) != nil {
			return false
		}
		output = pending
	}

	encoded, ok := tools.FixtureOutput(name, argument, output)
	return ok && encoded == value
}

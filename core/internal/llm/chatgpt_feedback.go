package llm

import "github.com/GkIgor/jay-ia/core/internal/tools"

func suggestionNamespace(definition tools.Definition) map[string]any {
	properties := make(map[string]any)
	var required []string
	for _, field := range tools.SuggestionFields() {
		properties[field.Name] = map[string]any{
			"type": "string", "enum": field.Choices, "description": field.Description,
		}
		required = append(required, field.Name)
	}

	return map[string]any{
		"type": "namespace", "name": tools.SuggestionNamespace, "description": "Optional private tool suggestions for the Jay owner.",
		"tools": []any{map[string]any{
			"type": "function", "name": tools.SuggestionFunction, "description": definition.Description,
			"strict": true, "parameters": map[string]any{
				"type": "object", "properties": properties, "required": required, "additionalProperties": false,
			},
		}},
	}
}

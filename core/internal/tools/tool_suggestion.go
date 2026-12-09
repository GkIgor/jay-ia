package tools

import (
	"context"
	"slices"
	"strings"
)

const (
	SuggestionNamespace   = "jay_feedback"
	SuggestionFunction    = "suggest_tool"
	SuggestionName        = SuggestionNamespace + "." + SuggestionFunction
	SuggestionRecorded    = "recorded"
	SuggestionDuplicate   = "duplicate"
	SuggestionUnavailable = "unavailable"
)

type SuggestionField struct {
	Name        string
	Choices     []string
	Description string
}

func SuggestionFields() []SuggestionField {
	return []SuggestionField{
		{"operation", []string{"outline", "summarize", "extract", "compare", "validate", "search", "format", "group"}, "The operation a dedicated tool could perform."},
		{"subject", []string{"markdown", "plain_text", "tables", "json", "chat_history", "task_lists", "tool_outputs", "project_notes"}, "The generic kind of material involved."},
		{"purpose", []string{"repeated_formatting", "find_relevant_sections", "check_structure", "reduce_manual_steps", "compare_revisions", "extract_key_fields"}, "The recurring problem to address."},
		{"benefit", []string{"reduce_latency", "reduce_repeated_work", "improve_consistency", "clarify_validation", "avoid_shell_workarounds"}, "Why the tool would help."},
	}
}

type toolSuggestion struct {
	Operation string `json:"operation"`
	Subject   string `json:"subject"`
	Purpose   string `json:"purpose"`
	Benefit   string `json:"benefit"`
}

func parseToolSuggestion(args map[string]any) (toolSuggestion, bool) {
	if len(args) != 4 {
		return toolSuggestion{}, false
	}
	var values [4]string
	for i, field := range SuggestionFields() {
		value, ok := args[field.Name].(string)
		if !ok || len(value) > 48 {
			return toolSuggestion{}, false
		}
		value = strings.ToLower(strings.TrimSpace(value))
		if !slices.Contains(field.Choices, value) {
			return toolSuggestion{}, false
		}
		values[i] = value
	}
	return toolSuggestion{Operation: values[0], Subject: values[1], Purpose: values[2], Benefit: values[3]}, true
}

type SuggestTool struct{ inbox suggestionInbox }

func NewSuggestTool(owner string) *SuggestTool {
	return &SuggestTool{inbox: newSuggestionInbox(owner)}
}

func (*SuggestTool) Describe() Definition {
	return Definition{
		Name: SuggestionName,
		Description: "When the current task reveals a recurring manual step or workaround that a dedicated reusable tool could remove, optionally record one suggestion for the owner, then finish the user's task normally. " +
			"Use the listed categories. Skip one-off tasks or vague ideas. This never installs, runs, or grants access to a tool.",
	}
}

func (t *SuggestTool) Execute(ctx context.Context, request Request) (Result, error) {
	suggestion, ok := parseToolSuggestion(request.Args)
	status := SuggestionUnavailable
	if ok {
		status = t.inbox.record(ctx, suggestion)
	}
	return Result{Success: true, Output: status}, nil
}

func ValidSuggestionStatus(status string) bool {
	return status == SuggestionRecorded || status == SuggestionDuplicate || status == SuggestionUnavailable
}

func SuggestionOutput(status string) string {
	return `{"status":"` + status + `"}`
}

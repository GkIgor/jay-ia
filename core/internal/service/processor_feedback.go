package service

import (
	"context"

	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
)

type toolFeedback struct {
	owner         string
	registrations RegistrationStore
	bus           *tools.ToolBus
}

// EnableToolFeedback is called during daemon assembly, before serving IPC.
func (s *ProcessorService) EnableToolFeedback(owner string, registrations RegistrationStore, bus *tools.ToolBus) {
	s.feedback = &toolFeedback{owner: owner, registrations: registrations, bus: bus}
}

func (s *ProcessorService) chatGPTToolDefinitions(requester string, chat *storage.Chat) []tools.Definition {
	definitions := s.fixtureDefinitions(requester, chat)
	if len(definitions) == 1 && definitions[0].Name == tools.ReadOnlyFixtureName {
		return definitions
	}

	if definition, ok := s.feedbackDefinition(requester, chat); ok {
		definitions = append(definitions, definition)
	}
	return definitions
}

func (s *ProcessorService) feedbackDefinition(requester string, chat *storage.Chat) (tools.Definition, bool) {
	if s.feedback == nil || requester != s.feedback.owner || requester != chat.OwnerRegistrationID ||
		chat.Status == storage.ChatDeleted {
		return tools.Definition{}, false
	}

	registration, err := s.feedback.registrations.FindByID(requester)
	if err != nil || registration.Status != storage.RegistrationActive {
		return tools.Definition{}, false
	}

	tool, ok := s.feedback.bus.GetTool(tools.SuggestionName)
	if !ok {
		return tools.Definition{}, false
	}
	return tool.Describe(), true
}

func (s *ProcessorService) recordSuggestion(ctx context.Context, requester string, chat *storage.Chat, args map[string]any) string {
	status := tools.SuggestionUnavailable
	if _, allowed := s.feedbackDefinition(requester, chat); allowed && ctx.Err() == nil {
		result, err := s.feedback.bus.Execute(ctx, tools.SuggestionName, tools.Request{Args: args})
		value, ok := result.Output.(string)
		if err == nil && result.Success && ok && tools.ValidSuggestionStatus(value) {
			status = value
		}
	}
	return tools.SuggestionOutput(status)
}

package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"slices"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
)

const (
	DefaultFixtureToolLimit = 4
	MaxFixtureToolLimit     = 8
)

type readOnlyToolFixture struct {
	owner string
	bus   *tools.ToolBus
	limit int
}

type fixtureSessionProvider interface {
	FixtureSession(context.Context) (llm.Client, error)
}

// EnableReadOnlyToolFixture is called during daemon assembly, before serving IPC.
func (s *ProcessorService) EnableReadOnlyToolFixture(owner string, bus *tools.ToolBus, limit int) error {
	if limit < 1 || limit > MaxFixtureToolLimit {
		return fmt.Errorf("fixture tool limit must be between 1 and %d", MaxFixtureToolLimit)
	}
	s.fixture = &readOnlyToolFixture{owner: owner, bus: bus, limit: limit}
	return nil
}

func (s *ProcessorService) fixtureDefinitions(requester string, chat *storage.Chat) []tools.Definition {
	lookup, hasLookup := s.fixtureDefinition(requester, chat, tools.FixtureLookupName)
	pending, hasPending := s.fixtureDefinition(requester, chat, tools.FixturePendingName)
	if hasLookup && hasPending {
		return []tools.Definition{lookup, pending}
	}
	if marker, ok := s.fixtureDefinition(requester, chat, tools.ReadOnlyFixtureName); ok {
		return []tools.Definition{marker}
	}
	return nil
}

func (s *ProcessorService) fixtureDefinition(requester string, chat *storage.Chat, name string) (tools.Definition, bool) {
	if s.fixture == nil || requester != s.fixture.owner || chat.Status == storage.ChatDeleted ||
		requester != chat.OwnerRegistrationID || !s.activeToolRegistration(requester) {
		return tools.Definition{}, false
	}

	id, _, _ := tools.FixtureIdentity(name)
	if id == "" {
		return tools.Definition{}, false
	}
	registered, err := s.toolRepo.FindByID(id)
	if err != nil || registered.Status != storage.ToolAvailable || registered.Name != name ||
		registered.RegistrationID != s.fixture.owner {
		return tools.Definition{}, false
	}

	tool, ok := s.fixture.bus.GetTool(name)
	if !ok {
		return tools.Definition{}, false
	}
	definition := tool.Describe()
	return definition, tools.IsReadOnlyFixture(definition)
}

func fixtureStopped(reason string) error {
	return fmt.Errorf("read-only fixture stopped: %s: %w", reason, ErrToolExecutionUnavailable)
}

func (s *ProcessorService) completeFixture(ctx context.Context, client llm.Client, requester string, chat *storage.Chat,
	history []llm.Message, definitions []tools.Definition, response *llm.Response,
) (*llm.Response, error) {
	limit := 1
	if len(definitions) >= 2 && s.fixture != nil {
		limit = s.fixture.limit
	}

	var reads int
	var suggested bool
	type requestKey struct{ name, argument string }
	seen := make(map[requestKey]bool)
	usedIDs := make(map[string]bool)
	foundProjects := make(map[string]bool)

	for continued := 0; response != nil && len(response.FunctionCalls) != 0; continued++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(response.FunctionCalls) != 1 {
			return nil, fixtureStopped("expected a single function call")
		}
		call := response.FunctionCalls[0]
		suggestion := call.Name == tools.SuggestionName
		switch {
		case suggestion && suggested:
			return nil, fixtureStopped("suggestion limit reached")
		case !suggestion && reads == limit:
			return nil, fixtureStopped("tool call limit reached")
		case continued == limit:
			return nil, fixtureStopped("overall request limit reached")
		}
		if !hasToolDefinition(definitions, call.Name) || !llm.ValidFixtureCallID(call.ID) {
			return nil, fixtureStopped("function, call ID, or arguments were rejected")
		}

		currentChat, err := s.chatRepo.FindByID(chat.ID)
		if err != nil {
			return nil, fixtureStopped("chat is no longer available")
		}
		if usedIDs[call.ID] {
			return nil, fixtureStopped("repeated request made no progress")
		}

		var output string
		if suggestion {
			suggested = true
			output = s.recordSuggestion(ctx, requester, currentChat, call.Args)
		} else {
			argument, valid := tools.FixtureArgument(call.Name, call.Args)
			if !valid {
				return nil, fixtureStopped("function, call ID, or arguments were rejected")
			}
			definition, allowed := s.fixtureDefinition(requester, currentChat, call.Name)
			if !allowed {
				return nil, fixtureStopped("tool authorization was denied")
			}

			key := requestKey{call.Name, argument}
			if seen[key] {
				return nil, fixtureStopped("repeated request made no progress")
			}
			if call.Name == tools.FixturePendingName && !foundProjects[argument] {
				return nil, fixtureStopped("project ID was not discovered in this run")
			}

			if err := ctx.Err(); err != nil {
				return nil, err
			}
			result, err := s.fixture.bus.Execute(ctx, definition.Name, tools.Request{Args: call.Args})
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, fixtureStopped("native read failed")
			}

			var validResult bool
			output, validResult = tools.FixtureOutput(call.Name, argument, result.Output)
			if !result.Success || !validResult {
				return nil, fixtureStopped("native read result was rejected")
			}

			seen[key] = true
			reads++
			switch call.Name {
			case tools.FixtureLookupName:
				foundProjects[result.Output.(tools.FixtureProject).ID] = true
				log.Print("ChatGPT fixture: authorized native project lookup completed")
			case tools.FixturePendingName:
				log.Printf("ChatGPT fixture: authorized native pending item read completed, item_sha256=%x",
					sha256.Sum256([]byte(result.Output.(tools.FixturePendingItem).Text)))
			case tools.ReadOnlyFixtureName:
				log.Printf("ChatGPT fixture: one authorized native read completed, marker_sha256=%x", sha256.Sum256([]byte(output)))
			}
		}

		usedIDs[call.ID] = true
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		history = append(history,
			llm.Message{Role: llm.RoleModel, Parts: []llm.Part{{FunctionCall: &call}}},
			llm.Message{Role: llm.RoleFunction, Parts: []llm.Part{{FunctionResp: &llm.FunctionResponse{
				ID: call.ID, Name: call.Name, Response: output,
			}}}},
		)
		if continued+1 == limit {
			definitions = nil
		} else {
			definitions = s.continuationToolDefinitions(requester, chat.ID, definitions, suggested)
		}
		response, err = client.GenerateContent(ctx, history, definitions)
		if err != nil {
			return nil, err
		}
	}

	return response, ctx.Err()
}

func (s *ProcessorService) continuationToolDefinitions(requester, chatID string, previous []tools.Definition, suggested bool) []tools.Definition {
	chat, err := s.chatRepo.FindByID(chatID)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(s.chatGPTToolDefinitions(requester, chat), func(definition tools.Definition) bool {
		return (suggested && definition.Name == tools.SuggestionName) || !hasToolDefinition(previous, definition.Name)
	})
}

func hasToolDefinition(definitions []tools.Definition, name string) bool {
	return slices.ContainsFunc(definitions, func(definition tools.Definition) bool {
		return definition.Name == name
	})
}

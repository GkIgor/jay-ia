package service

import (
	"context"
	"crypto/sha256"
	"log"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/permission"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
)

type readOnlyToolFixture struct {
	owner string
	bus   *tools.ToolBus
}

type fixtureSessionProvider interface {
	FixtureSession(context.Context) (llm.Client, error)
}

// EnableReadOnlyToolFixture is called during daemon assembly, before serving IPC.
func (s *ProcessorService) EnableReadOnlyToolFixture(owner string, bus *tools.ToolBus) {
	s.fixture = &readOnlyToolFixture{owner: owner, bus: bus}
}

func (s *ProcessorService) fixtureFor(requester string, chat *storage.Chat) (tools.Definition, bool) {
	if s.fixture == nil || requester != s.fixture.owner || requester != chat.OwnerRegistrationID {
		return tools.Definition{}, false
	}
	registered, err := s.toolRepo.FindByID(tools.ReadOnlyFixtureID)
	if err != nil || registered.Status != storage.ToolAvailable || registered.Name != tools.ReadOnlyFixtureName ||
		registered.RegistrationID != s.fixture.owner {
		return tools.Definition{}, false
	}
	allowed, err := s.evaluator.Evaluate(nil, permission.AccessRequest{
		RequesterID: requester, ResourceOwnerID: registered.RegistrationID, TargetScope: storage.ScopeTools,
		ResourceID: registered.ID, RequestedAction: storage.ActionRead | storage.ActionExecute,
	})
	if err != nil || !allowed {
		return tools.Definition{}, false
	}
	tool, ok := s.fixture.bus.GetTool(tools.ReadOnlyFixtureName)
	if !ok {
		return tools.Definition{}, false
	}
	definition := tool.Describe()
	return definition, tools.IsReadOnlyFixture(definition)
}

func (s *ProcessorService) completeFixture(ctx context.Context, client llm.Client, requester string, chat *storage.Chat, history []llm.Message, response *llm.Response) (*llm.Response, error) {
	if len(response.FunctionCalls) != 1 {
		return nil, ErrToolExecutionUnavailable
	}
	call := response.FunctionCalls[0]
	definition, allowed := s.fixtureFor(requester, chat)
	if !allowed || call.Name != definition.Name || !llm.ValidFixtureCallID(call.ID) || call.Args == nil || len(call.Args) != 0 {
		return nil, ErrToolExecutionUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := s.fixture.bus.Execute(ctx, definition.Name, tools.Request{Args: call.Args})
	marker, validMarker := result.Output.(string)
	if err != nil || !result.Success || !validMarker || !tools.ValidFixtureMarker(marker) {
		return nil, ErrToolExecutionUnavailable
	}
	log.Printf("ChatGPT fixture: one authorized native read completed, marker_sha256=%x", sha256.Sum256([]byte(marker)))

	continued := append(history,
		llm.Message{Role: llm.RoleModel, Parts: []llm.Part{{FunctionCall: &call}}},
		llm.Message{Role: llm.RoleFunction, Parts: []llm.Part{{FunctionResp: &llm.FunctionResponse{
			ID: call.ID, Name: call.Name, Response: marker,
		}}}},
	)
	final, err := client.GenerateContent(ctx, continued, []tools.Definition{definition})
	if err != nil {
		return nil, err
	}
	if final == nil || len(final.FunctionCalls) != 0 {
		return nil, ErrToolExecutionUnavailable
	}
	return final, ctx.Err()
}

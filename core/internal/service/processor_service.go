package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/GkIgor/jay-ia/core/internal/latency"
	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/permission"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
)

const (
	DefaultAgentID      = "jay_agent"
	DefaultHistoryLimit = 100
	DefaultLLMTimeout   = 30 * time.Second
)

var ErrToolExecutionUnavailable = errors.New("tool execution is unavailable in this workflow")

type ProcessorMessageStore interface {
	Create(msg storage.Message) error
	FindByID(id string) (*storage.Message, error)
	ListRecentByChat(chatID string, limit int) ([]*storage.Message, error)
}

type ProcessorService struct {
	msgRepo   ProcessorMessageStore
	chatRepo  ChatStore
	toolRepo  ToolStore
	ruleRepo  SharedRuleStore
	evaluator *permission.Evaluator
	llmClient llm.Client
	memory    *MemoryService
	chatLocks sync.Map
	fixture   *readOnlyToolFixture
	feedback  *toolFeedback
}

func NewProcessorService(
	msgRepo ProcessorMessageStore,
	chatRepo ChatStore,
	toolRepo ToolStore,
	ruleRepo SharedRuleStore,
	evaluator *permission.Evaluator,
	llmClient llm.Client,
	memory *MemoryService,
) (*ProcessorService, error) {
	if msgRepo == nil || chatRepo == nil || toolRepo == nil || ruleRepo == nil || evaluator == nil || llmClient == nil {
		return nil, errors.New("processor_service: dependencies must not be nil")
	}
	return &ProcessorService{
		msgRepo:   msgRepo,
		chatRepo:  chatRepo,
		toolRepo:  toolRepo,
		ruleRepo:  ruleRepo,
		evaluator: evaluator,
		llmClient: llmClient,
		memory:    memory,
	}, nil
}

func (s *ProcessorService) ProcessChat(ctx context.Context, requesterID string, chatID string) (*storage.Message, error) {
	cleanReq := strings.TrimSpace(requesterID)
	cleanChatID := strings.TrimSpace(chatID)

	if cleanReq == "" || cleanChatID == "" {
		return nil, storage.ErrInvalidArgument
	}

	chat, err := s.chatRepo.FindByID(cleanChatID)
	if err != nil {
		return nil, storage.ErrNotFound
	}
	if chat.Status == storage.ChatDeleted {
		return nil, storage.ErrNotFound
	}

	if cleanReq != chat.OwnerRegistrationID {
		rules, err := s.ruleRepo.ListByRegistration(chat.OwnerRegistrationID)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, err
		}

		allowed, err := s.evaluator.Evaluate(rules, permission.AccessRequest{
			RequesterID:     cleanReq,
			ResourceOwnerID: chat.OwnerRegistrationID,
			TargetScope:     storage.ScopeMessages,
			ResourceID:      cleanChatID,
			RequestedAction: storage.ActionWrite,
		})
		if err != nil || !allowed {
			return nil, storage.ErrForbidden
		}
	}

	gateValue, _ := s.chatLocks.LoadOrStore(cleanChatID, make(chan struct{}, 1))
	gate := gateValue.(chan struct{})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case gate <- struct{}{}:
		defer func() { <-gate }()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	history, err := s.msgRepo.ListRecentByChat(cleanChatID, DefaultHistoryLimit)
	if err != nil {
		return nil, err
	}

	llmHistory := toLLMMessages(history)

	candidateTools, err := s.toolRepo.ListAvailable()
	if err != nil {
		candidateTools = []*storage.Tool{}
	}

	authorizedTools := make([]*storage.Tool, 0, len(candidateTools))
	for _, tool := range candidateTools {
		if tool.RegistrationID == cleanReq {
			authorizedTools = append(authorizedTools, tool)
			continue
		}

		rules, err := s.ruleRepo.ListByRegistration(tool.RegistrationID)
		if err != nil || len(rules) == 0 {
			continue
		}

		allowed, err := s.evaluator.Evaluate(rules, permission.AccessRequest{
			RequesterID:     cleanReq,
			ResourceOwnerID: tool.RegistrationID,
			TargetScope:     storage.ScopeTools,
			ResourceID:      tool.ID,
			RequestedAction: storage.ActionRead,
		})
		if err == nil && allowed {
			authorizedTools = append(authorizedTools, tool)
		}
	}

	llmTools := toLLMTools(authorizedTools)

	procCtx, cancel := context.WithTimeout(ctx, DefaultLLMTimeout)
	defer cancel()

	if cleanReq == chat.OwnerRegistrationID && len(history) > 0 {
		s.addMemoryContext(procCtx, cleanReq, cleanChatID, history[len(history)-1], llmHistory)
	}
	if err := procCtx.Err(); err != nil {
		return nil, err
	}

	finishGeneration := latency.Measure(ctx, latency.Generation)
	defer finishGeneration()

	client := s.llmClient
	var fixtureDefinitions []tools.Definition
	if definitions := s.chatGPTToolDefinitions(cleanReq, chat); len(definitions) != 0 {
		if provider, ok := client.(fixtureSessionProvider); ok {
			client, err = provider.FixtureSession(procCtx)
			if err != nil {
				return nil, err
			}
			fixtureDefinitions = definitions
			llmTools = definitions
		}
	}

	resp, err := client.GenerateContent(procCtx, llmHistory, llmTools)
	if err != nil {
		return nil, err
	}
	if err := procCtx.Err(); err != nil {
		return nil, err
	}

	if len(fixtureDefinitions) == 1 && fixtureDefinitions[0].Name == tools.ReadOnlyFixtureName &&
		(resp == nil || len(resp.FunctionCalls) == 0) {
		return nil, ErrToolExecutionUnavailable
	}
	if resp != nil && len(resp.FunctionCalls) > 0 {
		if len(fixtureDefinitions) == 0 {
			return nil, ErrToolExecutionUnavailable
		}
		resp, err = s.completeFixture(procCtx, client, cleanReq, chat, llmHistory, fixtureDefinitions, resp)
		if err != nil {
			return nil, err
		}
	}

	finishGeneration()
	if resp == nil || strings.TrimSpace(resp.Text) == "" {
		return nil, errors.New("processor_service: LLM returned no text content")
	}

	msgID := generateMessageUUIDv4()
	agentMsg := storage.Message{
		ID:           msgID,
		ChatID:       cleanChatID,
		AuthorType:   storage.AuthorAgent,
		AuthorID:     DefaultAgentID,
		Role:         storage.RoleAssistant,
		Content:      strings.TrimSpace(resp.Text),
		ContentType:  storage.ContentTypeTextPlain,
		Status:       storage.MessageSent,
		MetadataJSON: "{}",
	}

	finishPersist := latency.Measure(ctx, latency.ReplyPersistence)
	err = s.msgRepo.Create(agentMsg)
	finishPersist()
	if err != nil {
		return nil, err
	}

	return s.msgRepo.FindByID(msgID)
}

func toLLMMessages(records []*storage.Message) []llm.Message {
	result := make([]llm.Message, 0, len(records))
	for _, rec := range records {
		if rec.Status == storage.MessageDeleted {
			continue
		}

		var role llm.Role
		if rec.AuthorType == storage.AuthorRegistration || rec.Role == storage.RoleUser {
			role = llm.RoleUser
		} else {
			role = llm.RoleModel
		}

		result = append(result, llm.Message{
			Role: role,
			Parts: []llm.Part{
				{Text: rec.Content},
			},
		})
	}
	return result
}

func toLLMTools(records []*storage.Tool) []tools.Definition {
	result := make([]tools.Definition, 0, len(records))
	for _, t := range records {
		result = append(result, tools.Definition{
			Name:        t.Name,
			Description: t.Description,
		})
	}
	return result
}

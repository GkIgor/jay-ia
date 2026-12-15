package service

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const (
	MemorySearchTool = "memory.search"
	MemoryReadTool   = "memory.read"
	MemorySaveTool   = "memory.save"

	maxChatMemoryPage    = 10
	maxChatMemoryExcerpt = 512
)

func (s *MemoryService) RegisterLocalTools(provider *tools.NativeProvider) {
	provider.RegisterTool(tools.NewLocalTool(tools.Definition{
		Name: MemorySearchTool, Description: "Search approved memory entries for an owned chat.",
	}, s.searchChatMemory))
	provider.RegisterTool(tools.NewLocalTool(tools.Definition{
		Name: MemoryReadTool, Description: "Read a bounded excerpt from approved local memory.",
	}, s.readChatMemory))
	provider.RegisterTool(tools.NewLocalTool(tools.Definition{
		Name: MemorySaveTool, Description: "Save an explicit note supplied by the local user.",
	}, s.Save))
}

func (s *MemoryService) searchChatMemory(ctx context.Context, owner string, req ipc.SearchChatMemoryRequest) (ipc.SearchChatMemoryResponse, error) {
	chatID := strings.TrimSpace(req.ChatID)
	if chatID == "" || req.Limit < 0 {
		return ipc.SearchChatMemoryResponse{}, storage.ErrInvalidArgument
	}
	before, err := decodeChatMemoryCursor(req.Before)
	if err != nil {
		return ipc.SearchChatMemoryResponse{}, err
	}
	limit := maxChatMemoryPage
	if req.Limit > 0 {
		limit = min(req.Limit, maxChatMemoryPage)
	}
	page, err := s.search(ctx, owner, chatID, ipc.SearchMemoryRequest{
		Topic: req.Topic, Query: req.Query, From: req.From, To: req.To, Limit: limit, Before: before,
	})
	if err != nil {
		return ipc.SearchChatMemoryResponse{}, err
	}

	response := ipc.SearchChatMemoryResponse{Matches: make([]ipc.ChatMemoryMatch, 0, len(page.Episodes))}
	for _, episode := range page.Episodes {
		response.Matches = append(response.Matches, ipc.ChatMemoryMatch{
			Reference: episode.ID, Topic: episode.Topic, RecordedAt: episode.Start, Excerpt: episode.Summary,
		})
	}
	if page.Next != nil {
		response.Next = base64.RawURLEncoding.EncodeToString([]byte(page.Next.Time + "/" + page.Next.ID))
	}
	return response, nil
}

func decodeChatMemoryCursor(cursor string) (*ipc.MemoryCursor, error) {
	if cursor == "" {
		return nil, nil
	}
	if len(cursor) > 100 {
		return nil, storage.ErrInvalidArgument
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	recorded, id, ok := strings.Cut(string(decoded), "/")
	if err != nil || !ok || recorded == "" {
		return nil, storage.ErrInvalidArgument
	}
	return &ipc.MemoryCursor{Time: recorded, ID: id}, nil
}

func (s *MemoryService) readChatMemory(ctx context.Context, owner string, req ipc.ReadChatMemoryRequest) (ipc.ReadChatMemoryResponse, error) {
	chatID := strings.TrimSpace(req.ChatID)
	if chatID == "" || !validMemoryID(req.Reference) {
		return ipc.ReadChatMemoryResponse{}, storage.ErrInvalidArgument
	}
	excerpt, err := s.repo.ReadChatExcerpt(ctx, owner, chatID, req.Reference, maxChatMemoryExcerpt)
	if err != nil {
		return ipc.ReadChatMemoryResponse{}, err
	}
	return ipc.ReadChatMemoryResponse{Reference: req.Reference, Excerpt: excerpt}, nil
}

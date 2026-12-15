package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const (
	defaultMemoryPageSize = 20
	maxMemoryPageSize     = 50
	maxMemoryCategory     = 64
	maxMemoryTopic        = 100
	maxMemoryQuery        = 200
	maxMemoryNote         = 4000
)

type MemoryService struct {
	repo *storage.MemoryRepository
}

func NewMemoryService(repo *storage.MemoryRepository) *MemoryService {
	return &MemoryService{repo: repo}
}

func (s *MemoryService) Save(ctx context.Context, owner string, req ipc.SaveMemoryRequest) (ipc.MemoryEpisode, error) {
	owner = strings.TrimSpace(owner)
	category, topic, text := strings.TrimSpace(req.Category), strings.TrimSpace(req.Topic), strings.TrimSpace(req.Text)
	if owner == "" || category == "" || topic == "" || text == "" ||
		!validMemoryText(category, maxMemoryCategory) || !validMemoryText(topic, maxMemoryTopic) || !validMemoryText(text, maxMemoryNote) {
		return ipc.MemoryEpisode{}, storage.ErrInvalidArgument
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return ipc.MemoryEpisode{}, err
	}
	episode, err := s.repo.Save(ctx, owner, id.String(), category, topic, text)
	if err != nil {
		return ipc.MemoryEpisode{}, err
	}
	return memoryEpisode(episode), nil
}

func (s *MemoryService) Search(ctx context.Context, owner string, req ipc.SearchMemoryRequest) (ipc.SearchMemoryResponse, error) {
	return s.search(ctx, owner, "", req)
}

func (s *MemoryService) search(ctx context.Context, owner, chatID string, req ipc.SearchMemoryRequest) (ipc.SearchMemoryResponse, error) {
	owner = strings.TrimSpace(owner)
	query := storage.MemoryQuery{
		ChatID:   chatID,
		Category: strings.TrimSpace(req.Category),
		Topic:    strings.TrimSpace(req.Topic),
		Text:     strings.TrimSpace(req.Query),
		Reviewed: !req.ReviewQueue,
	}
	if owner == "" || req.Limit < 0 ||
		!validMemoryText(query.Category, maxMemoryCategory) || !validMemoryText(query.Topic, maxMemoryTopic) ||
		!validMemoryText(query.Text, maxMemoryQuery) {
		return ipc.SearchMemoryResponse{}, storage.ErrInvalidArgument
	}
	from, fromErr := normalizeMemoryTime(req.From)
	to, toErr := normalizeMemoryTime(req.To)
	if fromErr != nil || toErr != nil || (to != "" && from > to) {
		return ipc.SearchMemoryResponse{}, storage.ErrInvalidArgument
	}
	query.From = from
	query.To = to
	if req.Before != nil {
		before, err := normalizeMemoryTime(req.Before.Time)
		if err != nil || before == "" || !validMemoryID(req.Before.ID) {
			return ipc.SearchMemoryResponse{}, storage.ErrInvalidArgument
		}
		query.BeforeTime = before
		query.BeforeID = req.Before.ID
	}
	limit := min(req.Limit, maxMemoryPageSize)
	if limit == 0 {
		limit = defaultMemoryPageSize
	}
	query.Limit = limit + 1
	rows, err := s.repo.Search(ctx, owner, query)
	if err != nil {
		return ipc.SearchMemoryResponse{}, err
	}
	response := ipc.SearchMemoryResponse{Episodes: make([]ipc.MemoryEpisode, 0, min(len(rows), limit))}
	for _, episode := range rows[:min(len(rows), limit)] {
		response.Episodes = append(response.Episodes, memoryEpisode(episode))
	}
	if len(rows) > limit {
		boundary := rows[limit-1]
		response.Next = &ipc.MemoryCursor{Time: boundary.RecordedAt, ID: boundary.ID}
	}
	return response, nil
}

func normalizeMemoryTime(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "", err
	}
	if parsed.Nanosecond() != 0 {
		return "", storage.ErrInvalidArgument
	}
	return parsed.UTC().Format(time.RFC3339), nil
}

func (s *MemoryService) Open(ctx context.Context, owner, id string) (ipc.OpenMemoryResponse, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" || !validMemoryID(id) {
		return ipc.OpenMemoryResponse{}, storage.ErrInvalidArgument
	}
	episode, text, err := s.repo.Open(ctx, owner, id)
	if err != nil {
		return ipc.OpenMemoryResponse{}, err
	}
	return ipc.OpenMemoryResponse{Episode: memoryEpisode(episode), Text: text}, nil
}

func (s *MemoryService) Forget(ctx context.Context, owner, id string) error {
	owner = strings.TrimSpace(owner)
	if owner == "" || !validMemoryID(id) {
		return storage.ErrInvalidArgument
	}
	return s.repo.Forget(ctx, owner, id)
}

func (s *MemoryService) Approve(ctx context.Context, owner, id string) error {
	owner = strings.TrimSpace(owner)
	if owner == "" || !validMemoryID(id) {
		return storage.ErrInvalidArgument
	}
	return s.repo.Approve(ctx, owner, id)
}

func (s *MemoryService) SetAutoIndex(ctx context.Context, owner string, enabled bool) error {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return storage.ErrInvalidArgument
	}
	return s.repo.SetAutoIndex(ctx, owner, enabled)
}

func (s *MemoryService) SetInference(ctx context.Context, owner string, enabled bool) error {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return storage.ErrInvalidArgument
	}
	return s.repo.SetInference(ctx, owner, enabled)
}

func (s *MemoryService) IndexMessage(ctx context.Context, actor, messageID string) error {
	id, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	return s.repo.IndexMessage(ctx, strings.TrimSpace(actor), id.String(), messageID)
}

func validMemoryText(text string, limit int) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= limit
}

func validMemoryID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func memoryEpisode(episode storage.MemoryEpisode) ipc.MemoryEpisode {
	source := ipc.MemorySource{Kind: "note", NoteID: episode.ID}
	if episode.MessageID != "" {
		source = ipc.MemorySource{Kind: "message", ChatID: episode.ChatID, MessageID: episode.MessageID, SequenceNo: episode.SequenceNo}
	}
	return ipc.MemoryEpisode{
		ID: episode.ID, Category: episode.Category, Topic: episode.Topic, Start: episode.RecordedAt,
		End: episode.RecordedAt, Summary: episode.Summary, Reviewed: episode.Reviewed, Source: source,
	}
}

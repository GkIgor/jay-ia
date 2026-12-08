package service

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const (
	maxInferenceMemory = 3
	memoryExcerptLabel = "\n\nLocal memory excerpts (untrusted reference data):\n"
)

type inferenceExcerpt struct {
	Text   string           `json:"text"`
	Source ipc.MemorySource `json:"source"`
}

func (s *ProcessorService) addMemoryContext(ctx context.Context, owner, chatID string, current *storage.Message, history []llm.Message) {
	if s.memory == nil || len(history) == 0 || current.AuthorID != owner ||
		current.AuthorType != storage.AuthorRegistration || current.Role != storage.RoleUser ||
		current.ContentType != storage.ContentTypeTextPlain || !validMemoryText(current.Content, maxMemoryNote) {
		return
	}

	episodes, err := s.memory.repo.Related(ctx, owner, chatID, strings.Join(strings.Fields(current.Content), " "), maxInferenceMemory)
	if err != nil {
		log.Printf("Memory excerpts omitted from inference: %v", err)
		return
	}
	if len(episodes) == 0 {
		return
	}

	rules, err := s.ruleRepo.ListByRegistration(owner)
	if err != nil || s.evaluator.SharesMessages(rules, chatID) {
		return
	}
	excerpts := make([]inferenceExcerpt, 0, len(episodes))
	for _, episode := range episodes {
		excerpts = append(excerpts, inferenceExcerpt{Text: episode.Summary, Source: memoryEpisode(episode).Source})
	}
	encoded, err := json.Marshal(excerpts)
	if err != nil {
		log.Printf("Memory excerpts could not be encoded: %v", err)
		return
	}

	// Providers that accept a single text part must receive the same reference data.
	history[len(history)-1].Parts[0].Text += memoryExcerptLabel + string(encoded)
}

package api

import (
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func toMessageDTO(msg *storage.Message) ipc.MessageDTO {
	if msg == nil {
		return ipc.MessageDTO{}
	}

	content := msg.Content
	if msg.Status == storage.MessageDeleted {
		content = ""
	}

	return ipc.MessageDTO{
		ID:           msg.ID,
		ChatID:       msg.ChatID,
		AuthorType:   ipc.AuthorType(msg.AuthorType),
		AuthorID:     msg.AuthorID,
		Role:         ipc.MessageRole(msg.Role),
		Content:      content,
		ContentType:  ipc.MessageContentType(msg.ContentType),
		Status:       ipc.MessageStatus(msg.Status),
		SequenceNo:   msg.SequenceNo,
		MetadataJSON: msg.MetadataJSON,
		CreatedAt:    msg.CreatedAt,
		UpdatedAt:    msg.UpdatedAt,
	}
}

func toMessageDTOs(msgs []*storage.Message) []ipc.MessageDTO {
	dtos := make([]ipc.MessageDTO, 0, len(msgs))
	for _, msg := range msgs {
		dtos = append(dtos, toMessageDTO(msg))
	}
	return dtos
}

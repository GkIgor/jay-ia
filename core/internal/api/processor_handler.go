package api

import (
	"context"
	"errors"

	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type ProcessorHandler struct {
	svc *service.ProcessorService
}

func NewProcessorHandler(svc *service.ProcessorService) (*ProcessorHandler, error) {
	if svc == nil {
		return nil, errors.New("processor_handler: processor service must not be nil")
	}
	return &ProcessorHandler{svc: svc}, nil
}

func (h *ProcessorHandler) RegisterRoutes(router *Router) {
	if router == nil {
		return
	}
	router.Register(ipc.MsgProcessChat, h.handleProcessChat)
}

func (h *ProcessorHandler) handleProcessChat(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.ProcessChatRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}

	msg, err := h.svc.ProcessChat(ctx, req.ClientID, payload.ChatID)
	if errors.Is(err, service.ErrToolExecutionUnavailable) {
		return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrNotImplemented, err.Error(), ""), nil
	}
	if err != nil {
		return nil, err
	}

	resp := toProcessChatResponse(msg)
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

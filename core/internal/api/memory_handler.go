package api

import (
	"context"

	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type MemoryHandler struct {
	service       *service.MemoryService
	registrations *service.RegistrationService
	localTools    *tools.ToolBus
}

func NewMemoryHandler(svc *service.MemoryService, registrations *service.RegistrationService, localTools *tools.ToolBus) *MemoryHandler {
	return &MemoryHandler{service: svc, registrations: registrations, localTools: localTools}
}

func (h *MemoryHandler) RegisterRoutes(router *Router) {
	registerLocalTool[ipc.SaveMemoryRequest](router, h.registrations, h.localTools, ipc.MsgSaveMemory, service.MemorySaveTool)
	registerLocalTool[ipc.SearchChatMemoryRequest](router, h.registrations, h.localTools, ipc.MsgSearchChatMemory, service.MemorySearchTool)
	registerLocalTool[ipc.ReadChatMemoryRequest](router, h.registrations, h.localTools, ipc.MsgReadChatMemory, service.MemoryReadTool)
	router.Register(ipc.MsgSearchMemory, h.search)
	router.Register(ipc.MsgOpenMemory, h.open)
	router.Register(ipc.MsgForgetMemory, h.forget)
	router.Register(ipc.MsgSetMemoryIndex, h.setIndex)
	router.Register(ipc.MsgApproveMemory, h.approve)
	router.Register(ipc.MsgSetMemoryInference, h.setInference)
}

func (h *MemoryHandler) search(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.SearchMemoryRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}
	result, err := h.service.Search(ctx, req.ClientID, payload)
	if err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, result)
}

func (h *MemoryHandler) open(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.MemoryByIDRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}
	result, err := h.service.Open(ctx, req.ClientID, payload.ID)
	if err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, result)
}

func (h *MemoryHandler) forget(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.MemoryByIDRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}
	if err := h.service.Forget(ctx, req.ClientID, payload.ID); err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, nil)
}

func (h *MemoryHandler) approve(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.MemoryByIDRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}
	if err := h.service.Approve(ctx, req.ClientID, payload.ID); err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, nil)
}

func (h *MemoryHandler) setIndex(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.SetMemoryPreferenceRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}
	if payload.Enabled == nil {
		return nil, storage.ErrInvalidArgument
	}
	if err := h.service.SetAutoIndex(ctx, req.ClientID, *payload.Enabled); err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, nil)
}

func (h *MemoryHandler) setInference(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.SetMemoryPreferenceRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}
	if payload.Enabled == nil {
		return nil, storage.ErrInvalidArgument
	}
	if err := h.service.SetInference(ctx, req.ClientID, *payload.Enabled); err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, nil)
}

package api

import (
	"context"
	"errors"

	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type RegistrationHandler struct {
	svc *service.RegistrationService
}

func NewRegistrationHandler(svc *service.RegistrationService) (*RegistrationHandler, error) {
	if svc == nil {
		return nil, errors.New("registration_handler: registration service must not be nil")
	}
	return &RegistrationHandler{svc: svc}, nil
}

func (h *RegistrationHandler) RegisterRoutes(router *Router) {
	if router == nil {
		return
	}
	router.Register(ipc.MsgRegisterClient, h.handleRegisterClient)
	router.Register(ipc.MsgUnregisterClient, h.handleUnregisterClient)
	router.Register(ipc.MsgUpdateRegistration, h.handleUpdateRegistration)
	router.Register(ipc.MsgGetRegistration, h.handleGetRegistration)
	router.Register(ipc.MsgListRegistrations, h.handleListRegistrations)
	router.Register(ipc.MsgUpdateSharedRules, h.handleUpdateSharedRules)
	router.Register(ipc.MsgListSharedRules, h.handleListSharedRules)
}

func (h *RegistrationHandler) handleRegisterClient(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.RegisterClientRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}

	clientID := payload.ClientID
	if clientID == "" {
		clientID = req.ClientID
	}

	reg, err := h.svc.RegisterClient(ctx, clientID, payload.Metadata)
	if err != nil {
		return nil, err
	}

	resp := ipc.RegisterClientResponse{
		Registration: toRegistrationDTO(reg),
	}

	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

func (h *RegistrationHandler) handleUnregisterClient(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.UnregisterClientRequest
	_ = ipc.UnmarshalPayload(req.Payload, &payload)

	targetID := payload.ClientID
	if targetID == "" {
		targetID = req.ClientID
	}

	if err := h.svc.UnregisterClient(ctx, req.ClientID, targetID); err != nil {
		return nil, err
	}

	resp := ipc.UnregisterClientResponse{Success: true}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

func (h *RegistrationHandler) handleUpdateRegistration(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.UpdateRegistrationRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}

	targetID := payload.ClientID
	if targetID == "" {
		targetID = req.ClientID
	}

	reg, err := h.svc.UpdateRegistration(ctx, req.ClientID, targetID, storage.RegistrationStatus(payload.Status), payload.Metadata)
	if err != nil {
		return nil, err
	}

	resp := ipc.UpdateRegistrationResponse{
		Registration: toRegistrationDTO(reg),
	}

	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

func (h *RegistrationHandler) handleGetRegistration(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.GetRegistrationRequest
	_ = ipc.UnmarshalPayload(req.Payload, &payload)

	targetID := payload.RegistrationID
	if targetID == "" {
		targetID = req.ClientID
	}

	reg, err := h.svc.GetRegistration(ctx, req.ClientID, targetID)
	if err != nil {
		return nil, err
	}

	resp := ipc.GetRegistrationResponse{
		Registration: toRegistrationDTO(reg),
	}

	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

func (h *RegistrationHandler) handleListRegistrations(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	regs, err := h.svc.ListRegistrations(ctx, req.ClientID)
	if err != nil {
		return nil, err
	}

	resp := ipc.ListRegistrationsResponse{
		Registrations: toRegistrationDTOs(regs),
		Total:         len(regs),
	}

	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

func (h *RegistrationHandler) handleUpdateSharedRules(_ context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	var payload ipc.UpdateSharedRulesRequest
	if err := ipc.UnmarshalPayload(req.Payload, &payload); err != nil {
		return nil, err
	}

	count, revision, err := h.svc.UpdateSharedRulesIfRevision(req.ClientID, payload.Rules, payload.ExpectedRevision)
	if err != nil {
		return nil, err
	}

	resp := ipc.UpdateSharedRulesResponse{
		AppliedRulesCount: count,
		Revision:          revision,
	}

	return ipc.NewResponseEnvelope(req.RequestID, req.Type, resp)
}

func (h *RegistrationHandler) handleListSharedRules(_ context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
	response, err := h.svc.ListSharedRules(req.ClientID)
	if err != nil {
		return nil, err
	}
	return ipc.NewResponseEnvelope(req.RequestID, req.Type, response)
}

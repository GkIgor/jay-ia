package api

import (
	"context"

	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func registerOwnerOperation[Input, Output any](
	router *Router,
	registrations *service.RegistrationService,
	kind ipc.MessageType,
	run func(context.Context, string, Input) (Output, error),
) {
	router.Register(kind, func(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
		var input Input
		if err := ipc.UnmarshalPayload(req.Payload, &input); err != nil {
			return nil, err
		}
		owner, err := registrations.GetRegistration(ctx, req.ClientID, req.ClientID)
		if err != nil {
			return nil, err
		}
		if owner.Status != storage.RegistrationActive {
			return nil, storage.ErrNotFound
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := run(ctx, owner.ID, input)
		if err != nil {
			return nil, err
		}
		return ipc.NewResponseEnvelope(req.RequestID, req.Type, result)
	})
}

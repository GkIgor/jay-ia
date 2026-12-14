package api

import (
	"context"
	"encoding/json"

	"github.com/GkIgor/jay-ia/core/internal/latency"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func RegisterChatLatency(router *Router, journal *latency.Journal) {
	router.Register(ipc.MsgReportChatLatency, func(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
		if status := journal.Report(ctx, req.ClientID, req.Payload); status != ipc.ErrSuccess {
			return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, status, "chat latency report rejected", ""), nil
		}
		return ipc.NewResponseEnvelope(req.RequestID, req.Type, ipc.ChatLatencyResponse{Accepted: true})
	})
	if journal == nil {
		return
	}

	router.Use(func(next Handler) Handler {
		return func(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error) {
			switch req.Type {
			case ipc.MsgCreateMessage, ipc.MsgProcessChat:
				ctx, finish := journal.Observe(ctx, req)
				resp, err := next(ctx, req)
				finish(err == nil && resp != nil && resp.Status == ipc.ErrSuccess)
				return resp, err
			case ipc.MsgRegisterClient:
				resp, err := next(ctx, req)
				if resp != nil && resp.Status == ipc.ErrSuccess {
					var registration ipc.RegisterClientResponse
					if json.Unmarshal(resp.Payload, &registration) == nil && registration.Registration.ID == req.ClientID {
						latency.BindRegistration(ctx, req.ClientID)
						registration.ChatLatency = true
						if payload, err := ipc.MarshalPayload(registration); err == nil {
							resp.Payload = payload
						}
					}
				}
				return resp, err
			default:
				return next(ctx, req)
			}
		}
	})
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"

	"github.com/GkIgor/jay-ia/core/internal/permission"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type Handler func(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error)

type Middleware func(next Handler) Handler

type Router struct {
	handlers    map[ipc.MessageType]Handler
	middlewares []Middleware
	mu          sync.RWMutex
}

func NewRouter() *Router {
	return &Router{
		handlers:    make(map[ipc.MessageType]Handler),
		middlewares: make([]Middleware, 0),
	}
}

func (r *Router) Use(middlewares ...Middleware) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.middlewares = append(r.middlewares, middlewares...)
}

func (r *Router) Register(msgType ipc.MessageType, handler Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[msgType] = handler
}

func (r *Router) DispatchEnvelope(ctx context.Context, rawRequest []byte) *ipc.ResponseEnvelope {
	if len(rawRequest) == 0 {
		return ipc.NewErrorResponseEnvelope("", 0, ipc.ErrInvalidFormat, "empty request envelope", "")
	}

	var req ipc.RequestEnvelope
	if err := json.Unmarshal(rawRequest, &req); err != nil {
		return ipc.NewErrorResponseEnvelope("", 0, ipc.ErrInvalidFormat, "invalid JSON", err.Error())
	}

	if err := ipc.ValidateRequestEnvelope(&req); err != nil {
		switch {
		case errors.Is(err, ipc.ErrInvalidProtocolVersion):
			return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrInvalidFormat, "unsupported protocol version", err.Error())
		case errors.Is(err, ipc.ErrMissingRequestID), errors.Is(err, ipc.ErrMissingClientID):
			return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrInvalidFormat, "request_id and client_id are required", err.Error())
		case errors.Is(err, ipc.ErrUnknownMessageType):
			return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrInvalidFormat, "invalid message type", err.Error())
		default:
			return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrInvalidFormat, err.Error(), "")
		}
	}

	r.mu.RLock()
	h, exists := r.handlers[req.Type]
	mws := append([]Middleware(nil), r.middlewares...)
	r.mu.RUnlock()

	private := req.Type == ipc.MsgReportChatLatency || len(req.ChatLatency) != 0
	if !exists || h == nil {
		if !private {
			log.Printf("[RPC] type=%d reqID=%s => NOT_IMPLEMENTED", req.Type, req.RequestID)
		}
		return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrNotImplemented, "server does not support this command", fmt.Sprintf("type=%d", req.Type))
	}

	if !private {
		log.Printf("[RPC] type=%d reqID=%s client=%s => dispatch", req.Type, req.RequestID, req.ClientID)
	}

	finalHandler := h
	for i := len(mws) - 1; i >= 0; i-- {
		finalHandler = mws[i](finalHandler)
	}

	var resp *ipc.ResponseEnvelope
	var err error

	func() {
		defer func() {
			if p := recover(); p != nil {
				if private {
					log.Printf("[RPC Router] PANIC while processing command type=%d", req.Type)
				} else {
					log.Printf("[RPC Router] PANIC while processing command type=%d, reqID=%s: %v\n%s", req.Type, req.RequestID, p, debug.Stack())
				}
				resp = ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrInternalDatabase, "internal error while processing command", fmt.Sprintf("%v", p))
				err = nil
			}
		}()
		resp, err = finalHandler(ctx, &req)
	}()

	if resp != nil {
		if !private {
			log.Printf("[RPC] type=%d reqID=%s => status=%d", req.Type, req.RequestID, resp.Status)
		}
		return resp
	}

	if err != nil {
		errCode, msg := mapDomainErrorToIPC(err)
		if !private {
			log.Printf("[RPC] type=%d reqID=%s => ERROR status=%d msg=%s", req.Type, req.RequestID, errCode, msg)
		}
		return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, errCode, msg, err.Error())
	}

	return ipc.NewErrorResponseEnvelope(req.RequestID, req.Type, ipc.ErrInternalDatabase, "handler returned a nil response and nil error", "")
}

func (r *Router) Dispatch(ctx context.Context, rawRequest []byte) []byte {
	env := r.DispatchEnvelope(ctx, rawRequest)
	bytes, err := json.Marshal(env)
	if err != nil {

		return []byte(`{"protocol_version":1,"request_id":"","type":0,"status":5000,"error":{"message":"internal error while marshaling response"}}`)
	}
	return bytes
}

func mapDomainErrorToIPC(err error) (ipc.ErrorCode, string) {
	if err == nil {
		return ipc.ErrSuccess, ""
	}
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return ipc.ErrNotFound, "record not found"
	case errors.Is(err, storage.ErrSharedRulesConflict):
		return ipc.ErrConflict, "Sharing rules changed in another session."
	case errors.Is(err, storage.ErrAlreadyExists), errors.Is(err, storage.ErrOwnershipConflict):
		return ipc.ErrConflict, "resource or ownership conflict"
	case errors.Is(err, storage.ErrInvalidArgument), errors.Is(err, permission.ErrInvalidArgument):
		return ipc.ErrInvalidFormat, "invalid or malformed argument"
	case errors.Is(err, storage.ErrForbidden), errors.Is(err, storage.ErrDeleteRestricted):
		return ipc.ErrForbidden, "operation forbidden or blocked by a dependent resource"
	case errors.Is(err, storage.ErrInvalidOwner), errors.Is(err, storage.ErrInvalidChat), errors.Is(err, storage.ErrInvalidRegistration):
		return ipc.ErrNotFound, "parent resource does not exist"
	default:
		return ipc.ErrInternalDatabase, err.Error()
	}
}

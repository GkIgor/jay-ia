# Task 10 Implementation Specification: RPC Router and Dispatcher

- **Project:** Jay Core, Phase 3.5
- **Go package:** `core/internal/api`
- **Main file:** `router.go`
- **Dependencies:** `sdk/ipc` (Task 09), `core/internal/permission` (Task 08), `core/internal/storage` (Tasks 01–07)
- **Status:** Pending approval

## 1. Context

Task 09 introduced the strongly typed IPC enums, envelopes, and DTOs. Task 10 introduces the RPC router in `core/internal/api`. It decodes JSON frames from the UNIX socket, validates the envelope, calls the registered handler, maps domain errors, recovers from panics, and returns a JSON response.

## 2. Architecture

The router is the entry point for Core IPC requests. It keeps socket I/O separate from domain services and centralizes validation, middleware, and panic recovery.

## 3. Router API and middleware

```go
type Handler func(ctx context.Context, req *ipc.RequestEnvelope) (*ipc.ResponseEnvelope, error)

type Middleware func(next Handler) Handler

type Router struct {
    handlers    map[ipc.MessageType]Handler
    middlewares []Middleware
    mu          sync.RWMutex
}

func NewRouter() *Router
func (r *Router) Use(middlewares ...Middleware)
func (r *Router) Register(msgType ipc.MessageType, handler Handler)
func (r *Router) DispatchEnvelope(ctx context.Context, rawRequest []byte) *ipc.ResponseEnvelope
func (r *Router) Dispatch(ctx context.Context, rawRequest []byte) []byte
```

## 4. Domain error mapping

| Domain error | `status` | `error.message` |
| --- | --- | --- |
| `storage.ErrNotFound` | `ErrNotFound (4004)` | `record not found` |
| `storage.ErrAlreadyExists`, `storage.ErrOwnershipConflict` | `ErrConflict (4009)` | `resource or ownership conflict` |
| `storage.ErrSharedRulesConflict` | `ErrConflict (4009)` | `Sharing rules changed in another session.` |
| `storage.ErrInvalidArgument`, `permission.ErrInvalidArgument` | `ErrInvalidFormat (4000)` | `invalid or malformed argument` |
| `storage.ErrForbidden`, `storage.ErrDeleteRestricted` | `ErrForbidden (4003)` | `operation forbidden or blocked by a dependent resource` |
| `storage.ErrInvalidOwner`, `storage.ErrInvalidChat`, `storage.ErrInvalidRegistration` | `ErrNotFound (4004)` | `parent resource does not exist` |
| Panic | `ErrInternalDatabase (5000)` | `internal error while processing command` |
| Other internal errors | `ErrInternalDatabase (5000)` | Diagnostic from the underlying error |

Consumers use the numeric status for branching. The English message provides diagnostic context.

## 5. Acceptance criteria

- [ ] Keep `core/internal/api` free of import cycles.
- [ ] Build the repository and pass `go vet ./...` and `go test ./...`.
- [ ] Keep envelope dispatch separate from response serialization.
- [ ] Map domain errors to IPC status codes.
- [ ] Support middleware through `Router.Use`.
- [ ] Recover from panics and log stack traces.
- [ ] Release the `RWMutex` before calling the handler.
- [ ] Pass unit tests with `-race`.

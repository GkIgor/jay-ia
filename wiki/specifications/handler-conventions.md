# API and Application Service Conventions

These conventions apply to the RPC adapters in `core/internal/api` and application services in `core/internal/service`.

## 1. Layers

1. **Protocol and routing (`core/internal/api/router.go`).** Receive JSON frames, validate `RequestEnvelope`, run middleware, recover from panics, and map domain errors to IPC status codes.
2. **RPC adapters (`core/internal/api/*_handler.go`).** Decode command-specific payloads with `ipc.UnmarshalPayload`, pass context and arguments to the service, map domain entities to SDK DTOs with pure `toXDTO` helpers, and return `*ipc.ResponseEnvelope`. Leave database I/O and authorization to the service.
3. **Application services (`core/internal/service/*_service.go`).** Implement domain use cases, evaluate access with `PermissionEvaluator.Evaluate`, use storage repositories for I/O, and return Go domain errors such as `storage.ErrNotFound` or `storage.ErrForbidden`. Keep HTTP and RPC adapters outside the service.

## 2. Payloads and DTOs

- Define a request and response DTO per command in `sdk/ipc/messages.go`. Give reads and writes their own payload types.
- Keep entity-to-DTO conversion in private API helpers such as `toRegistrationDTO`.

## 3. Authorization and identity

- Read the requesting identity from `req.ClientID`.
- Evaluate permissions inside application service methods.
- Use `requesterID` as the sole source of the owner when writing sharing rules.

## 4. Diagnostics

Write integration diagnostics in English. Map failures to stable IPC status codes and leave localized UI copy to the client.

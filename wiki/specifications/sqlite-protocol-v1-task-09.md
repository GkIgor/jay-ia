# Task 09 Implementation Specification: IPC Frames and Serialization

- **Project:** Jay Core and SDK, Phase 3.5
- **Go package:** `sdk/ipc`
- **Main files:** `sdk/ipc/protocol.go`, `sdk/ipc/messages.go`
- **Dependencies:** None inside the project
- **Status:** Pending approval

## 1. Context

Task 08 introduced the permission evaluator in `core/internal/permission`. Task 09 defines serialization and message structure for IPC v1. The `sdk/ipc` package supplies shared data structures for the CLI, the C++ frontend, other clients, and the Jay Core daemon over a Unix domain socket carrying JSON.

## 2. SDK responsibilities

`sdk/ipc` is a leaf package with no imports from `core/internal`. It defines data contracts, protocol and domain enums, envelopes, and JSON utilities.

## 3. Protocol v1 types

```go
type ProtocolVersion uint8
const ProtocolVersionCurrent ProtocolVersion = 1

type MessageType uint16
type ErrorCode uint16

type AuthorType uint8
type MessageRole uint8
type MessageContentType uint8
type MessageStatus uint8
type ChatStatus uint8
type ToolStatus uint8
```

## 4. Envelope types

```go
type RequestEnvelope struct {
    ProtocolVersion ProtocolVersion `json:"protocol_version"`
    RequestID       string          `json:"request_id"`
    ClientID        string          `json:"client_id"`
    Type            MessageType     `json:"type"`
    Payload         json.RawMessage `json:"payload"`
}

type ResponseEnvelope struct {
    ProtocolVersion ProtocolVersion `json:"protocol_version"`
    RequestID       string          `json:"request_id"`
    Type            MessageType     `json:"type"`
    Status          ErrorCode       `json:"status"`
    Error           *ErrorInfo      `json:"error,omitempty"`
    Payload         json.RawMessage `json:"payload,omitempty"`
}

type ErrorInfo struct {
    Message string `json:"message"`
    Details string `json:"details,omitempty"`
}
```

`RequestID` is a UUID used to correlate replies.

## 5. Compatibility

1. The SDK serializes a nil input payload as `{}`.
2. The numeric error code is in `status`. The `error` object contains `message` and optional `details`.
3. Requests with protocol version zero or a version above `ProtocolVersionCurrent` return `ErrInvalidFormat (4000)`.
4. Integration diagnostics are in English. Consumers use `status` to handle failures and provide their own localized UI text.

## 6. Acceptance criteria

- [ ] Build `sdk/ipc` with `go build ./...`.
- [ ] Pass `go vet ./...` and `go test ./...` across the repository.
- [ ] Define `MessageType` and `ErrorCode` as `uint16` enums with the specified numeric values.
- [ ] Define independent SDK domain enums for authors, messages, chats, and tools.
- [ ] Keep `ErrorInfo` to `message` and `details`.
- [ ] Serialize nil payloads as `{}`.
- [ ] Implement `MarshalPayload`, `UnmarshalPayload`, `NewRequestEnvelope`, `NewResponseEnvelope`, and `NewErrorResponseEnvelope`.
- [ ] Pass all JSON serialization unit tests.

## Chat latency extension

Request 351 and optional telemetry metadata on requests 300 and 350 are described in the [chat latency journal](chat-latency-journal.md). Existing clients can omit the metadata.

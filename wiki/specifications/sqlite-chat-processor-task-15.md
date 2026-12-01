# Task 15 Implementation Specification: Chat Processing Service

- **Project:** Jay Core, Phase 3.5
- **Go packages:** `core/internal/service` and `core/internal/api`
- **Main files:** `core/internal/service/processor_service.go`, `core/internal/api/processor_handler.go`, `core/internal/api/processor_mapper.go`
- **Dependencies:** `sdk/ipc` (Task 09), `core/internal/llm` (Task 02), `core/internal/permission` (Task 08), `core/internal/storage` (Tasks 04–07), RPC router (Task 10), handler conventions (Task 11)
- **Status:** Pending approval

---

## 1. Context

Tasks 11 through 14 introduced the services for registrations, chats, message CRUD, and tools.

Task 15 connects IPC to `llm.Client` through `ProcessorService`:

- `MsgProcessChat (350)` starts inference for a chat. The service loads active messages, checks which available tools the requester can access, calls the LLM, and persists the generated reply atomically in sequence as `AuthorAgent` and `RoleAssistant`.
- The current workflow returns `5001` (`ErrNotImplemented`) with a structured error when an LLM response contains a tool call. Consent and execution still require a pull-compatible contract and tool isolation as defined by ADRs 0006 and 0007.
- The proposed integration for `trigger_agent = true` in `MsgCreateMessage (300)` has the message service call `ProcessorService.ProcessChat` and populate `ProcessedMessage` in `CreateMessageResponse`.

---

## 2. Responsibilities

```text
[ IPC socket: JSON bytes ]
           │
           ▼
[ Router (core/internal/api) ]
   - Validates JSON envelopes and dispatches MsgProcessChat (350)
   - Maps errors to IPC error codes and recovers from panics
           │
           ▼
[ ProcessorHandler (core/internal/api) ]
   - Decodes ProcessChatRequest
   - Calls ProcessorService.ProcessChat
   - Maps the generated message to ipc.MessageDTO and builds ProcessChatResponse
           │
           ▼
[ ProcessorService (core/internal/service) ]
   - Checks authorization before taking the lock
   - Serializes inference per chat with mutexes stored in chatLocks
   - Loads history and converts it with toLLMMessages
   - Reads authorized tools and converts them with toLLMTools
   - Applies the 30-second provider timeout and honors context cancellation
   - Calls llmClient.GenerateContent
   - Persists the generated message as AuthorAgent and RoleAssistant
```

---

## 3. Acceptance criteria

- [ ] Separate routing, handling, and processing. Only the service uses `llm.Client`.
- [ ] Support `MsgProcessChat (350)`.
- [ ] Use a mutex per `chatID` stored in `sync.Map`. Check authorization before acquiring it.
- [ ] Isolate the `toLLMMessages` and `toLLMTools` mappers.
- [ ] Filter authorized tools by `requesterID`.
- [ ] Persist generated messages with `AuthorAgent` and `RoleAssistant`.
- [ ] Run unit tests with `llm.MockClient` without third-party API keys or network access.
- [ ] Pass `go vet ./...` and `go test ./...` across the repository.
- [ ] Pass all tests with `-race`.

# Task 11 Implementation Specification: Registration Service and Handlers

- **Project:** Jay Core, Phase 3.5
- **Go packages:** `core/internal/service` and `core/internal/api`
- **Main files:** `core/internal/service/registration_service.go`, `core/internal/api/registration_handler.go`
- **Dependencies:** `sdk/ipc` (Task 09), `core/internal/permission` (Task 08), `core/internal/storage` (Tasks 03 and 06), RPC router (Task 10)
- **Status:** Pending approval

---

## 1. Context

Tasks 08, 09, and 10 introduced the permission evaluator, the IPC package with strongly typed DTOs, and the generic RPC router.

Task 11 introduces the application service and RPC handlers for registrations and logical identities:

- `MsgRegisterClient (100)`: Idempotently registers and re-registers logical identities.
- `MsgUnregisterClient (101)`: Unregisters an identity and physically deletes its record.
- `MsgUpdateRegistration (102)`: Updates identity metadata and status.
- `MsgGetRegistration (103)`: Looks up a logical identity.
- `MsgListRegistrations (104)`: Lists identities known to the Core.
- `MsgUpdateSharedRules (105)`: Atomically replaces the rules using `{ "expected_revision": "...", "rules": [...] }`. The client gets the revision from RPC 106. The response includes the new `revision` and `applied_rules_count`. A stale revision returns `4009` and applies no changes. A missing revision or rules list returns `4000`. To clear the rules, send an explicit empty list and the current revision.
- `MsgListSharedRules (106)`: Returns persisted rules for the registration identified by the envelope's `client_id`. The request payload is `{}` and the response is `{ "revision": "...", "rules": [...] }`. A registration with no rules receives revision `"0"` and an empty list. The payload accepts no alternate owner.

RPC 105 requires a revision from every client, including older clients. The requirement prevents a stale edit from overwriting a newer one. SQLite checks the revision and replaces the rules in the same transaction.

---

Rule replacement validates every entry before writing. Scope, match type and action bits must be supported. Wildcard and regex patterns must be syntactically valid. Omitted match type and action mask retain the existing exact-match and read defaults. A rejected batch leaves the rules and revision intact.

## 2. Architecture

```text
[ IPC socket: JSON bytes ]
           │
           ▼
[ Router (core/internal/api) ]
   - Validates JSON envelopes and dispatches by MessageType
   - Maps Go errors to IPC error codes
   - Recovers from panics
           │
           ▼
[ RegistrationHandler (core/internal/api) ]
   - Decodes operation-specific payloads with ipc.UnmarshalPayload
   - Calls the registration service
   - Maps entities to DTOs and builds ipc.ResponseEnvelope
           │
           ▼
[ RegistrationService (core/internal/service) ]
   - Coordinates registration use cases
   - Evaluates authorization with PermissionEvaluator
   - Uses RegistrationRepository and SharedRuleRepository for I/O
   - Returns standard Go domain errors
```

---

## 3. Acceptance criteria

- [ ] Separate routing, handlers, and services. The service uses repositories and the evaluator.
- [ ] Map IPC commands 100 through 106 to dedicated DTOs.
- [ ] Centralize authorization and use cases in `RegistrationService`.
- [ ] Keep DTO mapping in the registration handler.
- [ ] Pass `go vet ./...` and `go test ./...` across the repository.
- [ ] Pass all service and IPC handler unit tests, including with `-race`.

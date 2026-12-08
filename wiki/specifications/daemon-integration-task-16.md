# Especificação Técnica de Implementação — Task 16: Daemon Unix Socket Integration

**Projeto:** Jay Core — Fase 3.5  
**Pacote Go:** `core/cmd/jayd` e `core/internal/daemon`  
**Arquivos principais:** `core/cmd/jayd/main.go`, `core/internal/daemon/daemon.go`  
**Dependências obrigatórias:** `sdk/ipc` (Task 09), `core/internal/storage` (Tasks 04-07), `core/internal/service` (Tasks 11-15), `core/internal/api` (Tasks 10-15), `core/internal/ipc` (Task 03)  
**Status:** Aguardando aprovação

---

## 1. Contexto & Papel do Daemon como Composition Root

As Tasks 04 a 15 implementaram toda a arquitetura lógica e em camadas do Jay Core:
- Camada de Persistência SQLite (`storage`)
- Sistema Declarativo de Permissões (`permission`)
- Motor de LLM (`llm`)
- Serviços de Aplicação (`service`): `RegistrationService`, `ChatService`, `MessageService`, `ToolService`, `ProcessorService`
- Roteador RPC e Handlers (`api`): `Router`, `RegistrationHandler`, `ChatHandler`, `MessageHandler`, `ToolHandler`, `ProcessorHandler`

O pacote `core/internal/daemon` atua como o **Composition Root** exclusivo da aplicação, sendo o único local responsável por construir o grafo completo de dependências sem conter regras de negócio.

A **Task 16** consolida a Fio Condutor da aplicação no executável headless `jayd` (`core/cmd/jayd/main.go`), integrando o servidor Unix Domain Socket com a suíte de serviços e repositórios.

---

## 2. Diagrama de Bootstrap e Arquitetura Unificada

```
[ Sinal SO: SIGINT/SIGTERM ]
            │
            ▼
[ jayd (core/cmd/jayd/main.go) ]
   - Carrega .env (godotenv)
   - Inicializa Daemon (daemon.NewDaemon)
   - Aguarda encerramento gracioso
            │
            ▼
[ Daemon (core/internal/daemon/daemon.go) — Composition Root ]
   ├── buildStorage()          -> StorageEngine (SQLite ~/.jay/jay.db com Pragmas & Migrations)
   ├── buildRepositories()     -> Repositories (Registration, SharedRule, Chat, Message, Tool)
   ├── buildServices()         -> PermissionEvaluator & LLMClient + 5 Serviços de Aplicação
   ├── buildHandlersAndRouter()-> Router RPC com os 5 Handlers (19 rotas cadastradas)
   └── ipc.NewRawServer()      -> Unix Domain Socket Server (XDG_RUNTIME_DIR/jay/jay.sock)
```

---

## 3. Critérios de Aceite da Task

- [ ] Executável `jayd` compilado com sucesso (`go build ./core/cmd/jayd`).
- [ ] Bootstrap modularizado via builders privados (`buildStorage`, `buildRepositories`, `buildServices`, `registerHandlers`).
- [ ] Validação estrita de `LLM_PROVIDER` desconhecido com retorno de erro explícito.
- [ ] Conexão transparente via Unix Domain Socket entre os envelopes do SDK IPC e o Router RPC.
- [ ] Encerramento gracioso ordenado (`server.Close` → `engine.Close`).
- [ ] `go vet ./...` e `go test ./...` sem falhas em todo o repositório.
- [ ] 100% dos testes aprovados sob concorrência (`-race`).

## Runtime lifecycle

- Reserve the socket before opening SQLite. Keep an exclusive advisory lock on the persistent sibling file `jay.sock.lock` while the IPC server owns the endpoint. A running listener without a lock file also blocks startup. Remove an existing socket only after a local probe reports connection refused and the socket inode matches the one inspected before the probe.
- Read from the socket independently of request processing. Each connection executes RPCs and emits their replies in arrival order. The request queue has 100 pending slots in addition to an active request. Exceeding that capacity closes the session and cancels its context. Concurrent connections remain independent.
- Treat read EOF as session termination and cancel the active RPC. Unix stream EOF also occurs on a write half-close. Clients must keep both directions open until they receive all expected replies.
- On shutdown, close the listener, cancel connection contexts, close accepted sockets, and wait for their handlers before closing SQLite. `Stop` waits up to five seconds. `Shutdown(ctx)` uses the caller's deadline. If it expires, cleanup continues while the process remains alive, and storage stays open until the handlers return. The `jayd` executable reports a shutdown error and exits on that deadline.
- Verify with the IPC and daemon lifecycle tests. They cover socket reservation and recovery, request order and queue overflow, EOF, pipelined RPCs, canceled inference, shutdown deadlines, and the recent-history regression. Tests use isolated runtime directories, disposable SQLite databases, and local providers.

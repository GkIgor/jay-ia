# Formato de Memória

## Objetivo

Descrever como informações de memória devem ser organizadas conceitualmente.

## Categorias mínimas

- memória durável
- contexto de trabalho
- estado transitório

## Definições

### Memória durável

Registra fatos persistentes relevantes para continuidade da Jay.

Exemplos:

- preferências do usuário
- relações importantes
- hábitos recorrentes
- contexto profissional duradouro

### Contexto de trabalho

Registra o que está sendo tratado agora ou em janela de tempo curta.

Exemplos:

- tarefa atual
- objetivo em andamento
- conversa recente
- foco temporário

### Estado transitório

Registra condições operacionais momentâneas.

Exemplos:

- compilando
- aguardando resposta
- executando ação
- baixando arquivos

## Metadados desejáveis

- origem
- data
- relevância
- confiança
- possibilidade de revisão

## Distinções obrigatórias

Memória não é:

- base de conhecimento
- log bruto
- histórico integral de chat
- estado operacional efêmero sem curadoria

## Relação com conhecimento

Conhecimento responde a algo como:

> "o que a Jay considera verdade sobre um domínio"

Memória responde a algo como:

> "o que a Jay lembra sobre a continuidade do usuário e de sua própria experiência"

## Requisitos arquiteturais

- memória deve ser consultável pelo Planner
- memória deve influenciar continuidade da personalidade
- memória deve poder ser revisada e atualizada
- memória deve evitar crescimento descontrolado de ruído irrelevante

## Regra

Formato de memória não deve ser confundido com base de conhecimento nem com histórico bruto de conversa.

## Local Core implementation

Migration v2 adds a SQLite catalog alongside the existing chat tables. It preserves existing chats and does not index them retroactively. Both types of episode are scoped to the active registration that owns them. Shared chat rules grant access to the original chat under the existing IPC rules and do not grant access to another registration's memory catalog. The registration ID has the existing IPC v1 trust model.

### Three flows

- **Session context.** Inference still uses the current chat's window of up to 100 non-deleted messages. An independently authorized enrichment step can add short, approved excerpts to the current user message.
- **Explicit notes.** A client supplies a category, topic, and up to 4,000 characters of text. The catalog points to that note. Forgetting removes the saved note and its excerpt.
- **Automatic candidates.** Indexing starts disabled. Once enabled per registration, the Core can index new local plain-text user messages up to 2,000 characters submitted by that chat's owner under their own author ID. Each candidate represents one message. Its category is `conversation`, its topic is the current chat title limited to 100 characters, and its time range is the message timestamp. It enters a review queue. Approval makes it discoverable in regular search. Automatic capture is limited to 200 candidates and approved episodes per owner. A capture can be skipped if its source becomes unavailable or indexing fails after the message is persisted. There is no background retry or backfill.

The catalog stores a literal excerpt of at most 160 characters. It performs no semantic summarization, topic grouping, sensitivity classification, or relevance ranking. Automatic episodes store a source pointer and excerpt, and the complete text stays in the message table. Source editing, message deletion, and chat deletion invalidate associated episodes. Disabling indexing or deactivating the registration revokes automatic episodes and opt-in. Explicit notes are hidden while the registration is inactive. Forgetting an automatic episode removes the catalog row and retains a per-message marker to prevent re-indexing of that message. These rules govern retrieval from the live database. File-level erasure and backup retention are outside this slice.

### Discovery and source access

Search filters category and topic and matches literal terms against those fields and the stored excerpt, using SQLite's case folding. It never matches the full source. Optional `from` and `to` filters are inclusive RFC 3339 timestamps at whole-second precision, normalized to UTC. Results are sorted by timestamp and ID, newest first, with a default page of 20 and maximum of 50. In a stable catalog, continuation using the returned cursor and the same filters does not skip or repeat results. Source revocations take effect on subsequent reads, including in the middle of pagination.

`Open` takes one episode ID and rechecks owner and source visibility before returning exactly one note or chat message. The same operation lets an owner inspect a pending candidate. It never traverses source references to more messages. Indexing, discovery, review, and source reads execute locally without shell calls or provider requests. Memory RPC results travel over the local Unix socket.

### Optional reuse in inference

Reusing memory in inference is disabled by default and requires separate consent per active registration. It runs only for an owner processing their latest plain-text user message in a chat without matching message-sharing grants at the time of lookup. The current message must contain a complete multiword catalog topic as a literal phrase separated by whitespace. Lookup excludes pending episodes, other owners, and episodes from the current chat. It selects at most three approved excerpts, each up to 160 characters, and attaches them with source identifiers as a JSON block labeled untrusted reference data inside the existing user message. It does not open source text or add a system instruction. Without an eligible match, the provider receives the original recent-context request.

An authorized generation request sends those excerpts and identifiers to the configured provider together with the existing chat context. Responses are stored in the current chat and may reflect the excerpts. Opting out prevents future enrichment. It cannot retract material already sent to a provider or remove it from existing replies. Deactivation clears both opt-ins. Rule, source, and consent changes are respected at subsequent lookups. A request already assembled may continue with the excerpts selected earlier.

| IPC v1 | Request | Response |
| --- | --- | --- |
| 550 Save | `category`, `topic`, `text` | Episode with excerpt |
| 551 Search | Optional `category`, `topic`, `query`, `from`, `to`, `review_queue`, `limit`, `before` | `episodes` and optional `next` cursor |
| 552 Open | `id` | `episode` and source `text` |
| 553 Forget | `id` | Success envelope |
| 554 Set index | `enabled` | Success envelope |
| 555 Approve | `id` | Success envelope |
| 556 Set inference consent | `enabled` | Success envelope |

The IPC and storage tests cover restart, migration without backfill, stable pagination, time filtering, exact reference selection, review and approval, cross-owner isolation, source invalidation, opt-out, bounded capture, and the data delivered to a local test provider with and without consent. Retention policy, semantic grouping, and broader Planner-driven selection remain open.

### Local memory tools

The owner can invoke these tools through the local CLI and Unix socket. A dedicated native bus handles the operations separately from the IPC metadata catalog and model tool sessions. The IPC boundary checks that the registration is active. SQLite enforces the owner and source scope at search and again at read. The existing local IPC trust model still applies.

| Tool | Local request | Result |
| --- | --- | --- |
| `memory.search` | 557, `jay memory search CHAT_ID` with optional `--topic`, `--query`, `--from`, `--to`, `--limit` and `--before` | Up to 10 approved catalog entries with 160-character excerpts, opaque episode references and an optional next cursor. |
| `memory.read` | 558, `jay memory read CHAT_ID REFERENCE` | Up to 512 characters from the exact authorized source. |
| `memory.save` | 550, `jay memory save CATEGORY TOPIC` with note text on standard input | The existing explicit note operation. |

Search and read require a chat owned by the active registration. They include approved episodes from that chat and explicit notes owned by the registration. Indexed history from other chats, pending candidates, revoked sources, and other owners' records are outside the scope. Search output omits underlying chat and message identifiers. Search and read use the existing catalog and never save data.

The local tools are absent from model requests. The current inference workflow has no trusted per-action confirmation for a model-proposed save. A local client can still explicitly save a note via request 550. The separate owner opt-in for the existing automatic inference excerpts follows the policy above.

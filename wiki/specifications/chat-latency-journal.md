# Chat latency journal

The daemon records timings for IPC message creation and chat processing. It
uses a separate SQLite file named `logs/chat-latency.sqlite3` under the
active chat database’s parent directory. A private directory and regular file owned by the
daemon user are required, with modes `0700` and `0600` respectively. An
in-memory or SQLite URI chat database has no neighboring journal. The chat
schema and history are independent of the journal.

## What is recorded

The Core uses a monotonic clock for each measured phase:

| Column | Core phase |
| --- | --- |
| `save_us` | User message insert and transaction |
| `generation_us` | Provider setup, inference, and any continuation and tool work performed during inference |
| `reply_persist_us` | Assistant reply insert and transaction |

A phase that never starts is SQL `NULL`. Save and generation have independent
status fields. Core durations exclude the socket round trip and the Qt frame.
The journal stores the last update time in UTC Unix seconds.

The optional Qt fields record the client's observations in milliseconds. A
visible attempt has a total, generation round trip, UI-to-frame time, and a
save round trip for Send. Retry starts a separate attempt with no save. A
non-visible attempt can have a client outcome and elapsed time, with no
visible total. A missing Qt outcome means the client did not report or the
report could not be retained. Untagged clients, including the CLI, create
standalone Core save or process rows and leave the Qt fields empty. Qt
reports scene graph frame submission and does not observe physical display.

The database holds only a daemon-generated opaque row key, timestamps,
controlled outcomes, and numbers. It stores no registration, chat, message,
request or client trace IDs, model identifier, credentials, content,
filesystem paths, or free-form errors.

## IPC v1 extension

A successful registration for the envelope's own registration ID can
advertise `payload.chat_latency: true`. After that, a client can add optional
top-level `chat_latency: {"token":"…","retry":false}` metadata to existing
requests 300 and 350. The token is 32 lowercase hexadecimal characters,
unique per attempt. Send uses the same token for both requests in the same
chat. A retry supplies a new token and sets `retry: true` on request 350.
An invalid tag leaves the ordinary chat request in effect.

After completing its measurement the client may send request 351
(`MsgReportChatLatency`). Its payload has `token`, `outcome`, and
`elapsed_ms`. A `visible` outcome also includes `generation_rpc_ms`,
`ui_frame_ms`, and for Send `save_rpc_ms`. Timings must be integers from 0
through 62,000, and the components must fit within the elapsed time. Only a
successful matching generation can receive a visible report. The daemon
accepts at most one report per token. Tags are scoped to the original socket,
registration and chat. At most 32 tokens per connection can be correlated,
each within two minutes. Accepting a report acknowledges validation and
best-effort queue submission. It does not guarantee a database write.
A disconnect discards the connection's tokens. A new connection cannot replay
its report. Clients without the capability use the original chat exchange.

## Retention and querying

A worker owns the journal and keeps the newest 2,048 rows by insert order.
The SQLite journal database has a 512-page limit and uses delete-mode rollback
journaling. A 64-item queue separates telemetry from chat. A full queue or an
unavailable or contended journal can drop samples. Writes have a short deadline.
On shutdown the worker drains for up to 250 ms after any current write, without
extending the socket or chat transaction. There is no telemetry network upload.

Use an owner session and a read-only SQLite connection:

```sh
sqlite3 -readonly /path/to/logs/chat-latency.sqlite3 '
  SELECT datetime(updated_at, "unixepoch") AS utc, kind, save_us,
         generation_us, reply_persist_us, qt_outcome, qt_total_ms,
         qt_save_rpc_ms, qt_generation_rpc_ms, qt_ui_frame_ms
  FROM chat_latency ORDER BY id DESC LIMIT 20;'
```

The isolated Core integration tests cover rejection of invalid and duplicate
reports, cross-socket correlation, and continued chat processing with a
contended or unusable journal. The desktop socket test can also verify
persisted measurements after restarting its temporary daemon.

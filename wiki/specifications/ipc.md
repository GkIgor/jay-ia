# IPC Boundary

IPC connects the Core to external clients, including frontends. The channel should be easy to inspect and independent of the internal implementation.

## Transport direction

The design favors local JSON-over-socket transport. The [IPC v1 specification](sqlite-protocol-v1-task-09.md) describes the implemented resource protocol. This page captures broader channel requirements.

## Requirements

- Support commands, correlated replies, structured errors, and reconnects.
- Support capability advertisement and a heartbeat or equivalent presence mechanism where required.
- Keep the boundary independent of graphics libraries and compatible with Go and other client languages.
- Make frames easy to inspect for debugging, client development, and regression tests.

The conceptual session flow is connection, capability advertisement, session acceptance, message exchange, and optional reconnect. Treat each client connection as a separate session so frontends can reconnect, use different capabilities, and fail independently. Core-emitted events are part of the conceptual channel. See the current resource protocol before relying on an event.

## Failures

Distinguish transport errors, invalid frames, rejected operations, unavailable resources, and denied access. Use stable codes for programmatic handling and English text for diagnostics.

## Open design questions

This document leaves final framing, local authentication, serialization beyond the current protocol, and binary media streaming open.

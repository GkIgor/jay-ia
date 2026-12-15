# Jay Core Wiki Index

The wiki records Jay's architecture, responsibilities, contracts, and decisions. Document significant changes here before or during implementation. Start with the [technical vision](README.md), then read the vision, relevant architecture, specifications, PRDs, and ADRs.

Use this index to find the right document when changing a component. Decisions about identity belong in vision. Boundaries and responsibilities belong in architecture and ADRs. Technical contracts belong in specifications. Implementation plans belong in PRDs and phases. The development guides cover setup, conventions, testing, and release.

## Vision

Purpose, fundamental principles, and project boundaries.

- [`vision/glossary.md`](vision/glossary.md)
- [`vision/goals.md`](vision/goals.md)
- [`vision/non-goals.md`](vision/non-goals.md)
- [`vision/principles.md`](vision/principles.md)

## Architecture

Responsibilities, limitations, and relationships between components.

- [`architecture/action-bus.md`](architecture/action-bus.md)
- [`architecture/container.md`](architecture/container.md)
- [`architecture/core-features.md`](architecture/core-features.md)
- [`architecture/core.md`](architecture/core.md)
- [`architecture/frontend.md`](architecture/frontend.md)
- [`architecture/knowledge.md`](architecture/knowledge.md)
- [`architecture/learning.md`](architecture/learning.md)
- [`architecture/llm-router.md`](architecture/llm-router.md)
- [`architecture/memory.md`](architecture/memory.md)
- [`architecture/openclaw.md`](architecture/openclaw.md)
- [`architecture/overview.md`](architecture/overview.md)
- [`architecture/planner.md`](architecture/planner.md)
- [`architecture/security.md`](architecture/security.md)
- [`architecture/tool-provider.md`](architecture/tool-provider.md)

## Specifications

Protocol, API, and storage contracts. Use [IPC v1](specifications/sqlite-protocol-v1-task-09.md) for the implemented Core wire format.

- [`specifications/action-protocol.md`](specifications/action-protocol.md)
- [`specifications/frontend-api.md`](specifications/frontend-api.md)
- [`specifications/handler-conventions.md`](specifications/handler-conventions.md)
- [`specifications/ipc.md`](specifications/ipc.md)
- [`specifications/local-reminders.md`](specifications/local-reminders.md)
- [`specifications/memory-format.md`](specifications/memory-format.md)
- [`specifications/plugin-api.md`](specifications/plugin-api.md)
- [`specifications/sqlite-chat-processor-task-15.md`](specifications/sqlite-chat-processor-task-15.md)
- [`specifications/sqlite-protocol-v1-task-09.md`](specifications/sqlite-protocol-v1-task-09.md)
- [`specifications/sqlite-registration-handler-task-11.md`](specifications/sqlite-registration-handler-task-11.md)
- [`specifications/sqlite-rpc-router-task-10.md`](specifications/sqlite-rpc-router-task-10.md)

## Product requirements

Implementation plans for individual phases. Completed plans form a historical record.

- [`prds/core-resource-architecture.md`](prds/core-resource-architecture.md)
- [`prds/phase-1.md`](prds/phase-1.md)
- [`prds/phase-2.md`](prds/phase-2.md)
- [`prds/phase-3.5-core-architecture.md`](prds/phase-3.5-core-architecture.md)
- [`prds/phase-3.md`](prds/phase-3.md)
- [`prds/phase-4.md`](prds/phase-4.md)
- [`prds/phase-5.md`](prds/phase-5.md)
- [`prds/phase-6.md`](prds/phase-6.md)
- [`prds/ui-redesign-luminous-glass.md`](prds/ui-redesign-luminous-glass.md)
- [`prds/ui-redesign-phases-5.5-and-6.md`](prds/ui-redesign-phases-5.5-and-6.md)

## Phases

Status and outcomes for development phases.


## Architecture decisions

Problems, alternatives, decisions, and consequences.

- [`decisions/0001-core-frontend-independence.md`](decisions/0001-core-frontend-independence.md)
- [`decisions/0002-isolated-runtime.md`](decisions/0002-isolated-runtime.md)
- [`decisions/0003-openclaw-executor.md`](decisions/0003-openclaw-executor.md)
- [`decisions/0004-wiki-source-of-truth.md`](decisions/0004-wiki-source-of-truth.md)
- [`decisions/0005-core-technology-stack.md`](decisions/0005-core-technology-stack.md)
- [`decisions/0006-explicit-and-sandboxed-tools.md`](decisions/0006-explicit-and-sandboxed-tools.md)
- [`decisions/0007-tools-isolated-from-ui.md`](decisions/0007-tools-isolated-from-ui.md)
- [`decisions/0008-native-tool-provider.md`](decisions/0008-native-tool-provider.md)

## Development

Environment setup, contribution guidelines, project structure, tests, and releases. See the [language conventions](development/coding-style.md).

- [`development/ai-agents.md`](development/ai-agents.md)
- [`development/coding-style.md`](development/coding-style.md)
- [`development/project-structure.md`](development/project-structure.md)
- [`development/raylib-ui-rendering.md`](development/raylib-ui-rendering.md)
- [`development/release.md`](development/release.md)
- [`development/setup.md`](development/setup.md)
- [`development/testing.md`](development/testing.md)

## Knowledge

Project wiki organization and the proposed internal knowledge base.

- [`knowledge/indexing.md`](knowledge/indexing.md)
- [`knowledge/learning-pipeline.md`](knowledge/learning-pipeline.md)
- [`knowledge/revision.md`](knowledge/revision.md)
- [`knowledge/search.md`](knowledge/search.md)
- [`knowledge/wiki-format.md`](knowledge/wiki-format.md)

## Future

Research and ideas that remain exploratory.

- [`future/animation-engine.md`](future/animation-engine.md)
- [`future/ideas.md`](future/ideas.md)
- [`future/plugin-runtime.md`](future/plugin-runtime.md)
- [`future/research.md`](future/research.md)
- [`future/roadmap.md`](future/roadmap.md)

## Using and maintaining the wiki

- Use simple, technical English. Explain responsibilities before implementation and use examples or diagrams where helpful.
- Record formal decisions in the appropriate ADR. Link to existing material across pages.
- When code, old decisions, and external notes disagree, verify the current wiki and resolve the inconsistency there.
- Keep each page focused and split large pages when they cover independent topics.
- Involve a maintainer when an important architectural decision is missing or a proposed change would alter an existing boundary.
- Keep the project wiki distinct from Jay's future internal knowledge base.

## Source and builds

The [workspace Makefile](../../Makefile) coordinates builds and runs across the two repositories. The [Core Makefile](../Makefile) builds the headless Go daemon and CLI. Older architecture decisions are in [docs/adr/](../docs/adr/).

The [C++ frontend](../../jay-frontend-cpp/wiki/index.md) owns the Raylib UI, avatar, and renderer. Its [build instructions](../../jay-frontend-cpp/wiki/development/build-instructions.md) document CMake and Ninja.

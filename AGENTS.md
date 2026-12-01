# Repository Guidelines

## Wiki-First Rule

This repository exists to build **Jay IA**, and [`wiki/`](wiki/) is the project’s source of truth for agents and humans. When implementation, planning, or a technical decision is unclear, consult the wiki first. If the answer is not documented, **do not invent policy**: ask a human, then record the answer in the correct wiki file.

Treat [`wiki/README.md`](wiki/README.md) as the project’s initial context and [`wiki/index.md`](wiki/index.md) as the living index of the book. If a page is added, renamed, split, or becomes important to navigation, update [`wiki/index.md`](wiki/index.md) in the same change.

## Required Reading Order

Before making decisions, read in this order:
- [`wiki/README.md`](wiki/README.md): project identity, goals, and initial architecture.
- [`wiki/index.md`](wiki/index.md): navigation and documentation hierarchy.
- [`wiki/vision/`](wiki/vision/): non-negotiable principles and non-goals.
- [`wiki/architecture/`](wiki/architecture/) and [`wiki/specifications/`](wiki/specifications/): component responsibilities and contracts.
- [`wiki/prds/`](wiki/prds/), [`wiki/phases/`](wiki/phases/), and [`wiki/decisions/`](wiki/decisions/): execution plan and recorded decisions.

Use the Karpathy-style documentation model here: the index points to the right chapter, and decisions should be grounded in the relevant chapter, not scattered through chat history.

## How Agents Should Work

For any task:
1. Find the relevant wiki pages before coding or proposing architecture.
2. Follow documented decisions even if implementation is missing.
3. If wiki and code disagree, assume the wiki is intended truth and flag the mismatch.
4. If knowledge is missing, ask a human for direction.
5. After clarification, register the result in the appropriate wiki location.
6. If there is any pending item, deferred improvement, test gap, mock, `TODO`, or unresolved follow-up, record it in the wiki and update that record when it is resolved or changed.
7. Format changed Go files with `gofmt` and changed C++ files with `clang-format -i`. Run the corresponding build with `go build`, `make build`, or `cmake --build build`. Follow the root C++ formatting configuration and preserve readable spacing.
8. Follow the [language conventions](wiki/development/coding-style.md). Write documentation and integration diagnostics in English. Keep source comments for non-obvious decisions or constraints and retain required directives.

Good destinations:
- vision changes: [`wiki/vision/`](wiki/vision/)
- architecture decisions: [`wiki/architecture/`](wiki/architecture/)
- formal decisions: [`wiki/decisions/`](wiki/decisions/)
- protocols/formats: [`wiki/specifications/`](wiki/specifications/)
- delivery planning: [`wiki/prds/`](wiki/prds/) or [`wiki/phases/`](wiki/phases/)
- operational follow-ups, deferred work, and test/mocks/TODO tracking: the most relevant wiki page for the topic, or a dedicated entry in [`wiki/future/`](wiki/future/), [`wiki/development/`](wiki/development/), or the applicable ADR/PRD

## Planning and wiki updates

Record implementation plans and their steps in the appropriate phase, PRD, or linked log. After a behavior change, update the relevant wiki page to reflect the implementation and its verification.

## Project Structure

Current repository structure is documentation-first:
- [`wiki/`](wiki/): source of truth and planning system
- [`wiki/knowledge/`](wiki/knowledge/): how Jay learns and curates knowledge
- [`wiki/development/`](wiki/development/): setup, style, testing, release notes

Application code and tests are now established. Their structure is documented in [`wiki/development/project-structure.md`](wiki/development/project-structure.md).

## Editing, Validation, and Commits

Keep Markdown concise, explicit, and non-duplicative. Prefer kebab-case filenames like `action-bus.md`; keep ADRs numbered like `0001-core-frontend-independence.md`.

Before finishing a change:
- verify the relevant wiki page was consulted
- update the wiki if a new decision was made
- update [`wiki/index.md`](wiki/index.md) if navigation changed
- avoid leaving important decisions only in commits or conversations

Use short imperative commits, for example: `docs: record memory ownership decision`.

## Audits

After a long, complex, or planned implementation, read the local audit profiles and include a short self-review for each:

- [UX](../agents/ux-agent.md) for frontend visual and interaction quality.
- [Code Review](../agents/code-review-agent.md) for memory, concurrency, and types.
- [Architecture](../agents/architect-agent.md) for responsibilities, boundaries, and wiki alignment.

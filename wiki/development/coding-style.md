# Development Style

## Principles

- Favor clarity over cleverness.
- Keep components decoupled, even when a local shortcut is easier.
- Define contracts before integrating components.
- Document decisions that would otherwise be implicit.

## Go formatting

- In Go, keep intentional blank lines between steps of a workflow after running gofmt.

## Architecture

- The Core should depend on interfaces.
- The frontend is a client of the Core.
- Providers should be interchangeable.
- Keep knowledge, memory, and execution separate.

## Language and documentation

- Write project documentation, integration diagnostics, and technical logs in English.
- Keep user-facing copy in the language of the interface. Localize failures at the presentation boundary and use protocol status codes for control flow.
- Use names and structure to explain the code. Keep comments for non-obvious constraints and technical decisions. Retain compiler directives and tooling annotations.
- Record significant architectural changes in the wiki. Document technical choices once they have been made.

## Naming conventions

- Use kebab-case for Markdown filenames.
- Number ADRs sequentially.
- Use established English names for technical components.

## Examples

Examples should illustrate contracts and responsibilities without introducing decisions that conflict with the documented architecture.

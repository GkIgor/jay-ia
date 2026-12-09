# Jay Animation Engine

**Status:** Discovery. An animated avatar that the model can direct is product intent. A dedicated Animation Engine is the proposed authoring path, not an approved implementation or an active feature.

## Proposed workflow

1. The creator makes the avatar model in a tool of their choice.
2. The creator imports the model into Jay Animation Engine, authors animations, and exports a package.
3. Jay imports the package and automatically exposes the authored animations as callable capabilities. The model chooses an available animation by its declared meaning; it does not manipulate frames, rigs, or renderer internals.
4. The desktop frontend plays the animation. The headless Core never loads the model or renders it. This follows [Core and frontend independence](../decisions/0001-core-frontend-independence.md) and the [action protocol](../specifications/action-protocol.md).

## What the design would need to prove

Author an animation outside Jay, import a package, and verify that the model can discover and request that animation without changing Core source code. Replacing the package should change the available animations without requiring the model to know how they were built. This is an evaluation target, not a shipped interface.

## Options discussed, not decided

- Packaging assets with a versioned manifest that names and describes animations.
- Discovering animations through one parameterized action rather than one tool definition per animation.
- Separating an independent editor, a frontend playback runtime, and a capability adapter.
- Handling reactive states such as idle or thinking locally, while letting the model choose intentional gestures.
- Starting with glTF/GLB for 3D. Whether to start in 2D, 3D, or support both remains open. No renderer, package schema, or IPC extension is selected here.

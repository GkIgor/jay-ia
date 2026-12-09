# Plugin runtime

**Status:** Requirements for exploration; no runtime selected.

The Go Core stays running while a plugin is installed or loaded. Reloading the Core, recompiling it into a new executable, or giving extensions unrestricted host access is not the target. The runtime needs a clear boundary with Go and must be fast, robust, secure, and tolerant of extension failures. This is distinct from the [Native Tool Provider](../decisions/0008-native-tool-provider.md), which remains the starting point.

The original question was whether Go code could be compiled and loaded dynamically. WebAssembly was explored as one option; Dart was also raised. Wazero and a native subprocess protocol were suggestions, not selections. Evaluate how a candidate handles loading without restart, failure containment, and an explicit, versioned contract for capabilities before choosing it. No implementation or compatibility guarantee is recorded here.

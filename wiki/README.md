# Jay

**Technical vision, version 0.2.** Draft.

## What Jay is

Jay is a persistent software agent designed to live on the user's computer. Its goal is to be a digital companion that evolves with the user. Jay has its own identity, durable memory, consistent personality, capacity for continuous learning, and operating environment. Its identity persists across changes of model or provider, including GPT, Claude, Gemini, and Ollama.

## Persistent operation

A conventional assistant interaction ends after the model replies. Jay continues running, maintains its state, memory, and goals, and interacts when the user wants. Opening the interface connects to an agent that already exists.

## Language models and knowledge

The LLM helps communicate, interpret, reason, and plan. Jay's curated knowledge provides the source of truth for domains it manages, including programming, Linux, the user's projects, documentation, workspaces, and preferences.

When Jay encounters a gap, it acknowledges it, asks the user or researches the topic, curates and records what it learns, and reuses it later. For example, if asked what Go is before learning about it, Jay can say, “I haven't learned that yet. Would you like to explain it, or should I look it up?” This keeps knowledge traceable and revisable while preserving continuity across models.

## Project goals

- Build a persistent agent with separate personality, memory, knowledge, and execution.
- Support continuous learning and non-intrusive digital companionship.
- Automate tasks within explicit limits and operate in isolation.
- Keep the project maintainable over years of evolution.

## Source of truth

This project wiki records principles, responsibilities, architecture, specifications, and plans. If an important decision is missing, ask for human direction and record it in the appropriate page. Jay's future internal knowledge base is a separate architectural concern.

## Architecture

```text
User
   ↓
Frontend
   ↓
Jay Core
   ├── Personality
   ├── Conversation
   ├── Planner
   ├── Memory
   ├── Knowledge
   ├── Learning
   ├── LLM Router
   └── Tool Bus
         ├── OpenClaw Provider
         ├── MCP Provider
         ├── Native Provider
         └── HTTP/API Provider
```

- **Frontend.** Owns Jay's visual and audio presence, including the avatar, voice, animation, rendering, microphone, notifications, and presentation of actions from the Core.
- **Core.** Owns operational identity, personality, internal state, conversation, planning, memory, knowledge, learning, and provider orchestration. Runs independently of any frontend.
- **Planner.** Turns an intention into an action plan. To learn Go, for example, it can plan research, source discovery, curation, recording, and later reuse.
- **OpenClaw.** A tool executor for shell, skills, MCP, automation, and integrations. Personality, memory, and knowledge belong to Jay.
- **Memory.** Records personal and operational continuity, including preferences, habits, recurring projects, relationships, and durable context.
- **Knowledge.** Records material Jay considers authoritative in the domains it manages. Ideally each item includes its source, date, confidence, and revision history.
- **State.** Describes transient activity, such as compiling, researching, waiting for a reply, or executing a task.

## Isolation and security

Jay should live in a persistent isolated environment with a dedicated user, its own filesystem, durable data, separation from the host, and no administrative privileges. The isolation mechanism remains open, including Podman, LXC/LXD, systemd-nspawn, and other options.

Screen, microphone, and webcam access should be mediated by the frontend and require explicit permission. Normal operation should use least privilege and avoid unrestricted host access.

## Core and frontend communication

The Core communicates intentions through a protocol. Conceptual actions include `avatar.wave`, `avatar.smile`, `speech.start`, `notify`, and `request.microphone`. The frontend interprets the actions and handles local rendering. This separation supports a headless Core, independent frontend restarts, multiple clients, and portability.

## Project phases

1. **Life.** Establish persistent headless operation, basic identity, and minimal memory.
2. **Body.** Add the first frontend, avatar, voice, and basic animations.
3. **Actions.** Add the Tool Bus and a tool executor for shell, files, and automation.
4. **Assisted autonomy.** Add bounded initiative through reminders, suggestions, scheduling, and periodic checks.
5. **Continuous learning.** Acquire, curate, assess, revise, and reuse knowledge.
6. **Digital companionship.** Deepen personality consistency, continuity, and presence across multiple clients. Parts of this phase remain exploratory.

## Long-term direction

Jay should evolve into a persistent personal agent with more frontends, providers, learning capacity, and a more refined presence while retaining its identity.

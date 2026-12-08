# Sign in with ChatGPT provider

Jay supports the OpenAI dynamic public-client flow for personal local installations. OpenAI also documents this flow for open-source apps. Review the applicable license and privacy notice before distributing Jay. OpenAI directs paid or remotely hosted apps to request access. Keep plan usage under the local account holder's control and available without an app fee or upgrade. Jay implements the documented HTTP protocol in Go and does not include code from the Sign in with ChatGPT DevKit. [Overview](https://developers.openai.com/siwc/token-sharing-open-source) · [Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/) · [DevKit license](https://github.com/openai/sign-in-with-chatgpt-devkit/blob/main/LICENSE)

## Connect a local account

Build with `make build`. Run `./bin/jay chatgpt login` and open the short-lived loopback link printed by the command in your browser. Jay binds the HTTP listener to `127.0.0.1` first and uses `/auth/callback` on an available port. OpenAI handles browser consent and returns the issued client ID. A public domain, pre-issued client ID, client secret, and API key are unnecessary for this flow. Review the account, workspace, and plan access in the browser. [Registration and sign-in](https://developers.openai.com/siwc/token-sharing-open-source/sign-in)

- `./bin/jay chatgpt status` lists the local registrations and the selected account.
- `./bin/jay chatgpt login --account CLIENT_ID` reauthorizes a saved registration. Omit the flag for the selected account. Use `--consent` when explicitly granting plan use again.
- `./bin/jay chatgpt login --new` connects another account or workspace. `./bin/jay chatgpt use CLIENT_ID` selects a saved registration.
- `./bin/jay chatgpt logout` revokes the selected renewable session and clears its local tokens. Pass a client ID to sign out of a different saved registration. If revocation cannot be confirmed after bounded retries, Jay reports local sign-out and directs you to ChatGPT Settings. [Accounts and sessions](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions)

## Enable inference

Run the local daemon as the same operating-system user who signed in:

```sh
LLM_PROVIDER=chatgpt ./bin/jayd
```

The ChatGPT provider requires owner-only `0700` directories at `XDG_RUNTIME_DIR` and its `jay` subdirectory. Use a local runtime controlled by the account holder. The socket and IPC client identity continue to follow the existing Jay protocol. Selecting a ChatGPT account affects only the provider credential used by new generation requests.

Use the normal chat flow and `./bin/jay process CHAT_ID`. The starting model is `gpt-6.2-sol`, from the official Go example. Set `CHATGPT_MODEL` to an eligible model slug for the selected account. Availability and quotas depend on the signed-in account and workspace. The adapter buffers the Responses event stream until completion before returning text through the existing Go interface. Normal inference sends no tools. The isolated acceptance fixture below is the only tool exception. [Models and inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference) · [Preview limits](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations)

## Credentials and data sent to OpenAI

Jay keeps the stable host ID and separate account records in `${XDG_CONFIG_HOME:-$HOME/.config}/jay/chatgpt/session.json`. This is the owner-only local-file option documented by OpenAI. The directory uses mode `0700`. Jay writes the file atomically with mode `0600`, rejects unsuitable files and permissions, and serializes rotating refresh tokens across the CLI and daemon. Keep the configuration directory on storage controlled by the local user. The loopback relay prints only a local link and sends the retained ID-token hint in the browser's OpenAI redirect. Tokens are outside IPC, the chat database, process arguments, and application logs. [Registration and sign-in](https://developers.openai.com/siwc/token-sharing-open-source/sign-in) · [Credential security](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions#credential-security)

An inference request sends the current chat context, plus any memory excerpts separately authorized in Jay, to `https://api.openai.com/v1/responses`. The access token authorizes this request for the selected plan. Jay uses `store: false` and `stream: true`. The provider fails on incomplete streams and reports plan or HTTP errors without switching billing paths. [Models and inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference) · [Usage and error recovery](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery)

Local tests use synthetic tokens, signed ID-token fixtures, loopback callbacks and a mock Responses HTTP stream. The live check below used a previously authorized Jay session. It covers that account and model at the time of the check.

## Isolated native tool acceptance

Use a disposable database, private socket runtime, and empty working directory so only synthetic chat data is sent. Start `jayd` with `LLM_PROVIDER=chatgpt` and `JAY_CHATGPT_FIXTURE_OWNER` set to the disposable IPC registration ID. Register a tool via the existing IPC with ID `jay-native-read-only-fixture` and name `jay_fixture.read_marker` as that registration. Create a chat owned by it and ask the model to call the fixture once with an empty object and return the marker exactly. Run the ordinary `ProcessChat` flow.

The daemon exposes only that namespaced fixture after checking its registration, chat ownership, and existing tool permission. It verifies one completed call, an empty argument object, and a valid call ID, rechecks registration before dispatch, and executes the read through the Tool Bus. The fixture reads a random in-memory value generated at daemon startup. On the same model and session the daemon submits the chat context, the previous completed output items and the result tied to the call ID, with further tool calls disabled. Only the final answer enters chat history. Tool output and model response bodies stay out of diagnostics. [Function calling](https://developers.openai.com/api/docs/guides/function-calling)

On 2026-12-08, a real text control returned HTTP 200 without a usable media type or declared content length. The adapter now accepts an absent `Content-Type` only when the body parses as SSE and completes. Explicit incompatible media types are rejected. The isolated live fixture then returned HTTP 200 and a completed SSE stream with one function call, followed by a single native read and a second HTTP 200 with a completed SSE stream and zero calls. Both responses omitted `Content-Type`. `ProcessChat` succeeded, `GetMessages` read back the same assistant message, and the answer matched the fixture's marker digest. The check used Jay's existing session and synthetic data.

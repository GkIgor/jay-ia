package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestChatGPTSelectionIsExplicit(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	client, err := buildLLMClient()
	if _, ok := client.(*llm.MockClient); !ok || err != nil {
		t.Fatalf("default provider = %T, %v", client, err)
	}

	t.Setenv("OPENROUTER_API_KEY", "synthetic-unused-key")
	client, err = buildLLMClient()
	if _, ok := client.(*llm.OpenRouterClient); !ok || err != nil {
		t.Fatalf("existing provider selection = %T, %v", client, err)
	}

	t.Setenv("LLM_PROVIDER", "chatgpt")
	runtime := filepath.Join(t.TempDir(), "runtime")
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(runtime, "jay"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := buildLLMClient(); err == nil {
		t.Fatal("enabled ChatGPT with an IPC runtime accessible by other users")
	}
	for _, directory := range []string{runtime, filepath.Join(runtime, "jay")} {
		if err := os.Chmod(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}
	client, err = buildLLMClient()
	if _, ok := client.(*llm.ChatGPTClient); !ok || err != nil {
		t.Fatalf("explicit ChatGPT opt-in = %T, %v", client, err)
	}
}

func TestChatGPTProviderThroughDaemonIPC(t *testing.T) {
	t.Setenv("JAY_CHATGPT_FEEDBACK_OWNER", "")
	t.Setenv("JAY_CHATGPT_FIXTURE_OWNER", "")
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string
			Store  *bool
			Stream bool
			Input  []struct{ Role, Content string }
			Tools  []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" ||
			r.Header.Get("Authorization") != "Bearer fixture-oauth-access" ||
			body.Model != llm.DefaultChatGPTModel || body.Store == nil || *body.Store || !body.Stream ||
			len(body.Tools) != 0 || len(body.Input) != 1 || body.Input[0].Role != "user" || body.Input[0].Content != "Synthetic text turn" {
			t.Error("ChatGPT request did not match its plan-usage contract")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Synthetic \"}\n\n",
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"reply\"}\n\n",
			"data: {\"type\":\"response.completed\"}\n\n")
	}))
	defer fixture.Close()
	target, err := url.Parse(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.openai.com" || r.URL.Path != "/v1/responses" {
			t.Error("unexpected Responses destination")
			return nil, fmt.Errorf("unexpected fixture request")
		}
		req := r.Clone(r.Context())
		req.URL.Scheme, req.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(req)
	})
	provider := llm.NewChatGPTClient("", func(context.Context) (string, error) {
		return "fixture-oauth-access", nil
	}, transport)
	_, socket := startIPCDaemon(t, t.TempDir(), provider)
	client := dialIPCTestClient(t, socket, "chatgpt_provider_test")
	chat := client.createChat("Synthetic ChatGPT flow")
	client.call(ipc.MsgRegisterTool, ipc.RegisterToolRequest{
		ID: tools.ReadOnlyFixtureID, Name: tools.ReadOnlyFixtureName, Description: "Catalog-only fixture",
	}, nil)
	client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "Synthetic text turn"}, nil)
	var result ipc.ProcessChatResponse
	client.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, &result)
	if result.ProcessedMessage.Content != "Synthetic reply" || result.ProcessedMessage.SequenceNo != 2 {
		t.Fatalf("unexpected generated response: %+v", result)
	}
	var history ipc.GetMessagesResponse
	client.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chat}, &history)
	if len(history.Messages) != 2 || history.Messages[1] != result.ProcessedMessage {
		t.Fatal("completed response was not persisted by the existing pipeline")
	}
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

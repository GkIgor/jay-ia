package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestChatGPTNativeFixtureRoundTripIPC(t *testing.T) {
	const userPrompt = "Use the synthetic read-only marker fixture and return the marker alone."
	const reasoningItem = `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"encrypted-fixture"}`
	const callItem = `{"type":"function_call","id":"fc_fixture","call_id":"call_fixture","namespace":"jay_fixture","name":"read_marker","arguments":"{}","status":"completed"}`
	const firstTerminal = `{"type":"response.completed","response":{"output":[` + reasoningItem + `,` + callItem + `]}}`
	var requests, tokens atomic.Int32
	var suppliedMarker atomic.Value
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model      string
			Store      *bool
			Stream     bool
			ToolChoice string `json:"tool_choice"`
			Parallel   *bool  `json:"parallel_tool_calls"`
			Input      []json.RawMessage
			Tools      []struct {
				Type, Name string
				Tools      []struct {
					Type, Name string
					Strict     bool
				}
			}
			Include []string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "bad request", 400)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" ||
			body.Model != llm.DefaultChatGPTModel || r.Header.Get("Authorization") != "Bearer fixture-session" ||
			body.Store == nil || *body.Store || !body.Stream || len(body.Include) != 1 || len(body.Input) == 0 ||
			!strings.Contains(string(body.Input[0]), userPrompt) {
			t.Error("unexpected Responses fixture request")
			http.Error(w, "bad request", 400)
			return
		}
		// The endpoint accepted stream semantics without supplying Content-Type.
		w.Header()["Content-Type"] = nil
		switch requests.Add(1) {
		case 1:
			if body.ToolChoice != "required" || len(body.Input) != 1 || body.Parallel == nil || *body.Parallel ||
				len(body.Tools) != 1 || body.Tools[0].Type != "namespace" || body.Tools[0].Name != tools.ReadOnlyFixtureNamespace ||
				len(body.Tools[0].Tools) != 1 || body.Tools[0].Tools[0].Name != tools.ReadOnlyFixtureFunction ||
				!body.Tools[0].Tools[0].Strict {
				t.Error("initial inference did not offer only the marker fixture")
			}
			fmt.Fprintf(w, "data: %s\n\n", firstTerminal)
		case 2:
			if body.ToolChoice != "none" || len(body.Tools) != 0 || body.Parallel != nil || len(body.Input) != 4 ||
				string(body.Input[1]) != reasoningItem || string(body.Input[2]) != callItem {
				t.Error("continuation did not replay the full history and completed function call")
				http.Error(w, "bad continuation", 400)
				return
			}
			var result struct {
				Type, Output string
				CallID       string `json:"call_id"`
			}
			if err := json.Unmarshal(body.Input[3], &result); err != nil ||
				result.Type != "function_call_output" || result.CallID != "call_fixture" || !tools.ValidFixtureMarker(result.Output) {
				t.Error("continuation sent an invalid function result")
				http.Error(w, "bad result", 400)
				return
			}
			suppliedMarker.Store(result.Output)
			fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", result.Output)
			fmt.Fprint(w, "data: {\"type\":\"response.completed\"}\n\n")
		default:
			t.Error("fixture allowed more than two Requests")
			http.Error(w, "request budget exhausted", 400)
		}
	}))
	defer fixture.Close()
	target, err := url.Parse(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	provider := llm.NewChatGPTClient("", func(context.Context) (string, error) {
		tokens.Add(1)
		return "fixture-session", nil
	}, fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.openai.com" || r.URL.Path != "/v1/responses" {
			return nil, fmt.Errorf("unexpected fixture destination")
		}
		req := r.Clone(r.Context())
		req.URL.Scheme, req.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(req)
	}))
	const owner = "chatgpt_fixture_test"
	t.Setenv("JAY_CHATGPT_FIXTURE_OWNER", owner)
	_, socket := startIPCDaemon(t, t.TempDir(), provider)
	client := dialIPCTestClient(t, socket, owner)
	chat := client.createChat("Synthetic acceptance fixture")
	client.call(ipc.MsgRegisterTool, ipc.RegisterToolRequest{
		ID: tools.ReadOnlyFixtureID, Name: tools.ReadOnlyFixtureName, Description: "Synthetic marker",
	}, nil)
	client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: userPrompt}, nil)
	var result ipc.ProcessChatResponse
	client.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, &result)
	if requests.Load() != 2 || tokens.Load() != 1 || result.ProcessedMessage.Content != suppliedMarker.Load() {
		t.Fatal("two-request fixture did not return the marker from the pinned session")
	}
	var history ipc.GetMessagesResponse
	client.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chat}, &history)
	if len(history.Messages) != 2 || history.Messages[1] != result.ProcessedMessage {
		t.Fatal("IPC did not recover the final persisted response")
	}
}

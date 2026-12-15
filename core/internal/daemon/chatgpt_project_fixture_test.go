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
	"time"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type projectResponseItem struct {
	Type      string `json:"type"`
	Role      string `json:"role"`
	CallID    string `json:"call_id"`
	Arguments string `json:"arguments"`
	Output    string `json:"output"`
}

type projectResponseRequest struct {
	Model    string                `json:"model"`
	Input    []projectResponseItem `json:"input"`
	Choice   string                `json:"tool_choice"`
	Store    *bool                 `json:"store"`
	Stream   bool                  `json:"stream"`
	Parallel *bool                 `json:"parallel_tool_calls"`
	Tools    []struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	} `json:"tools"`
	PreviousID string `json:"previous_response_id"`
}

func TestChatGPTProjectFixtureIPC(t *testing.T) {
	for _, tc := range []struct {
		name       string
		limit      string
		wantSteps  int32
		wantReason string
	}{
		{name: "early finish", wantSteps: 1},
		{name: "dependent reads", wantSteps: 3},
		{name: "equivalent repetition", wantSteps: 2, wantReason: "repeated request made no progress"},
		{name: "tool limit", limit: "1", wantSteps: 2, wantReason: "tool call limit reached"},
		{name: "duplicate arguments", wantSteps: 1, wantReason: "invalid fixture arguments"},
		{name: "one read then finish", wantSteps: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests, tokens atomic.Int32
			projectID := make(chan string, 1)
			pendingText := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				step := requests.Add(1)
				body := parseProjectRequest(t, r, tc.limit != "1" || step == 1)
				if body == nil {
					w.WriteHeader(400)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				switch step {
				case 1:
					if len(body.Input) != 1 || body.Input[0].Role != "user" {
						t.Error("first request included prior tool state")
					}
					switch tc.name {
					case "early finish":
						writeProjectFinal(w, "No lookup was needed.")
					case "duplicate arguments":
						writeProjectCall(w, tools.FixtureLookupFunction, "call_lookup", `{"name":"aurora","name":"aurora"}`)
					default:
						writeProjectCall(w, tools.FixtureLookupFunction, "call_lookup", `{"name":"aurora"}`)
					}
				case 2:
					id, ok := lookupIDFromReplay(t, body)
					if !ok {
						w.WriteHeader(400)
						return
					}
					if tc.name == "one read then finish" {
						writeProjectFinal(w, "The project was located.")
						return
					}
					if tc.name == "equivalent repetition" {
						writeProjectCall(w, tools.FixtureLookupFunction, "call_different", `{"name":" AURORA "}`)
						return
					}
					projectID <- id
					writeProjectCall(w, tools.FixturePendingFunction, "call_pending", fmt.Sprintf(`{"project_id":%q}`, id))
				case 3:
					id := <-projectID
					if len(body.Input) != 7 || body.Input[4].Type != "reasoning" || body.Input[5].CallID != "call_pending" ||
						body.Input[6].Type != "function_call_output" || body.Input[6].CallID != "call_pending" {
						t.Error("final request omitted a prior typed output or call ID")
						w.WriteHeader(400)
						return
					}
					if replayedID, ok := lookupIDFromReplay(t, body); !ok || replayedID != id {
						w.WriteHeader(400)
						return
					}
					var result tools.FixturePendingItem
					if err := json.Unmarshal([]byte(body.Input[6].Output), &result); err != nil ||
						result.ProjectID != id || !strings.HasPrefix(result.Text, "pending-") {
						t.Error("final request did not use the causally dependent result")
						w.WriteHeader(400)
						return
					}
					pendingText <- result.Text
					writeProjectFinal(w, result.Text)
				default:
					t.Error("more inference requests than expected")
					w.WriteHeader(400)
				}
			}))
			defer server.Close()
			_, client := startProjectFixture(t, server.URL, &tokens, tc.limit)
			chat := client.createChat("Synthetic project fixture")
			client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "Find the pending item of aurora."}, nil)
			requestID := client.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat})
			var response ipc.ResponseEnvelope
			if err := client.decoder.Decode(&response); err != nil {
				t.Fatal(err)
			}
			if response.RequestID != requestID || requests.Load() != tc.wantSteps || tokens.Load() != 1 {
				t.Fatalf("unexpected fixture behavior: status=%d, requests=%d, credential reads=%d", response.Status, requests.Load(), tokens.Load())
			}
			var history ipc.GetMessagesResponse
			client.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chat}, &history)
			if tc.wantReason != "" {
				if response.Status == 0 || response.Error == nil || !strings.Contains(response.Error.Message, tc.wantReason) || len(history.Messages) != 1 {
					t.Fatalf("fixture stop was not reported without persisting an answer: %+v", response)
				}
				return
			}
			var result ipc.ProcessChatResponse
			if response.Status != 0 || ipc.UnmarshalPayload(response.Payload, &result) != nil ||
				len(history.Messages) != 2 || result.ProcessedMessage != history.Messages[1] {
				t.Fatalf("completed fixture reply was not persisted: %+v", response)
			}
			if tc.name == "dependent reads" && result.ProcessedMessage.Content != <-pendingText {
				t.Fatal("persisted answer differed from the pending item")
			}
		})
	}
}

func TestChatGPTProjectFixtureCancellationAndRunIsolation(t *testing.T) {
	var tokens, requests atomic.Int32
	projectID := make(chan string, 1)
	waiting := make(chan struct{})
	canceled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := parseProjectRequest(t, r, true)
		if body == nil {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch requests.Add(1) {
		case 1:
			writeProjectCall(w, tools.FixtureLookupFunction, "call_lookup", `{"name":"aurora"}`)
		case 2:
			id, ok := lookupIDFromReplay(t, body)
			if !ok {
				w.WriteHeader(400)
				return
			}
			projectID <- id
			close(waiting)
			<-r.Context().Done()
			close(canceled)
		case 3:
			writeProjectCall(w, tools.FixturePendingFunction, "call_pending", fmt.Sprintf(`{"project_id":%q}`, <-projectID))
		default:
			t.Error("canceled or cross-run request caused another inference")
			w.WriteHeader(400)
		}
	}))
	defer server.Close()

	socket, client := startProjectFixture(t, server.URL, &tokens, "")
	chat := client.createChat("Canceled fixture run")
	client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "Look up aurora."}, nil)
	client.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat})
	await(t, waiting)
	if err := client.conn.Close(); err != nil {
		t.Fatal(err)
	}
	await(t, canceled)
	next := dialIPCTestClient(t, socket, client.id)
	var history ipc.GetMessagesResponse
	next.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chat}, &history)
	if len(history.Messages) != 1 {
		t.Fatal("canceled run persisted a partial answer")
	}
	fresh := next.createChat("Independent fixture run")
	next.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: fresh, Content: "Read a project."}, nil)
	requestID := next.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: fresh})
	var response ipc.ResponseEnvelope
	if err := next.decoder.Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.RequestID != requestID || response.Status != ipc.ErrNotImplemented || response.Error == nil ||
		!strings.Contains(response.Error.Message, "not discovered in this run") || requests.Load() != 3 || tokens.Load() != 2 {
		t.Fatalf("a previous run's project discovery was reused: %+v", response)
	}
}

func parseProjectRequest(t *testing.T, r *http.Request, expectTools bool) *projectResponseRequest {
	t.Helper()
	var body projectResponseRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPost ||
		r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer project-fixture-session" ||
		body.Model != llm.DefaultChatGPTModel || body.Store == nil || *body.Store || !body.Stream || body.PreviousID != "" {
		t.Error("invalid project fixture HTTP request")
		return nil
	}
	if !expectTools {
		if len(body.Tools) != 0 || body.Choice != "none" || body.Parallel != nil {
			t.Error("project fixture was offered after its last dispatch")
		}
		return &body
	}
	if body.Parallel == nil || *body.Parallel || body.Choice != "auto" ||
		len(body.Tools) != 1 || body.Tools[0].Type != "namespace" ||
		body.Tools[0].Name != tools.ReadOnlyFixtureNamespace || len(body.Tools[0].Tools) != 2 ||
		body.Tools[0].Tools[0].Name != tools.FixtureLookupFunction || body.Tools[0].Tools[1].Name != tools.FixturePendingFunction {
		t.Error("project request did not offer only the fixture tools")
		return nil
	}
	return &body
}

func lookupIDFromReplay(t *testing.T, body *projectResponseRequest) (string, bool) {
	t.Helper()
	var project tools.FixtureProject
	if len(body.Input) < 4 || body.Input[0].Role != "user" || body.Input[1].Type != "reasoning" ||
		body.Input[2].Type != "function_call" || body.Input[2].CallID != "call_lookup" ||
		body.Input[3].Type != "function_call_output" || body.Input[3].CallID != "call_lookup" ||
		json.Unmarshal([]byte(body.Input[3].Output), &project) != nil || !tools.ValidFixtureMarker(project.ID) {
		t.Error("prior lookup and output were not replayed together")
		return "", false
	}
	return project.ID, true
}

func writeProjectCall(w http.ResponseWriter, name, id, args string) {
	fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"reasoning\",\"encrypted_content\":\"fixture\"},{\"type\":\"function_call\",\"namespace\":\"jay_fixture\",\"name\":%q,\"call_id\":%q,\"arguments\":%q,\"status\":\"completed\"}]}}\n\n", name, id, args)
}

func writeProjectFinal(w http.ResponseWriter, text string) {
	fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", text)
	fmt.Fprint(w, "data: {\"type\":\"response.completed\"}\n\n")
}

func startProjectFixture(t *testing.T, urlString string, tokens *atomic.Int32, limit string) (string, *ipcTestClient) {
	t.Helper()
	target, err := url.Parse(urlString)
	if err != nil {
		t.Fatal(err)
	}
	provider := llm.NewChatGPTClient("", func(context.Context) (string, error) {
		tokens.Add(1)
		return "project-fixture-session", nil
	}, fixtureTransport(func(r *http.Request) (*http.Response, error) {
		req := r.Clone(r.Context())
		req.URL.Scheme, req.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(req)
	}))
	const owner = "project_fixture_owner"
	t.Setenv("JAY_CHATGPT_FIXTURE_OWNER", owner)
	t.Setenv("JAY_CHATGPT_FIXTURE_MAX_CALLS", limit)
	_, socket := startIPCDaemon(t, t.TempDir(), provider)
	client := dialIPCTestClient(t, socket, owner)
	if err := client.conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	client.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{ClientID: owner}, nil)
	for _, tool := range []struct{ id, name string }{
		{tools.FixtureLookupID, tools.FixtureLookupName}, {tools.FixturePendingID, tools.FixturePendingName},
	} {
		client.call(ipc.MsgRegisterTool, ipc.RegisterToolRequest{ID: tool.id, Name: tool.name}, nil)
	}
	return socket, client
}

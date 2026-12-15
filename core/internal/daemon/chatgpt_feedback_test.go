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
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const feedbackOwner = "tool_feedback_owner"
const feedbackArgs = `{"operation":"outline","subject":"markdown","purpose":"repeated_formatting","benefit":"reduce_latency"}`

type suggestionRequest struct {
	Tools []struct {
		Name  string
		Tools []struct {
			Name       string
			Strict     bool
			Parameters struct {
				Required             []string
				AdditionalProperties *bool
			}
		}
	}
	Model    string
	Input    []projectResponseItem
	Choice   string `json:"tool_choice"`
	Store    *bool
	Stream   bool
	Parallel *bool `json:"parallel_tool_calls"`
}

func TestChatGPTFeedbackPersistsAndDeduplicatesAfterRestart(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("JAY_CHATGPT_FEEDBACK_OWNER", feedbackOwner)
	t.Setenv("JAY_CHATGPT_FIXTURE_OWNER", "")
	var requests atomic.Int32
	provider := newFeedbackProvider(t, func(w http.ResponseWriter, body suggestionRequest) {
		switch requests.Add(1) {
		case 1:
			validateFeedbackDefinition(t, body)
			writeSuggestionCall(w, "call_suggestion", feedbackArgs)
		case 2:
			checkFeedbackFinalRequest(t, body)
			checkFeedbackOutput(t, body, tools.SuggestionRecorded)
			writeProjectFinal(w, "Suggestion recorded. Here is the outline.")
		case 3:
			validateFeedbackDefinition(t, body)
			writeSuggestionCall(w, "call_suggestion", `{"benefit":"Reduce_Latency","purpose":"repeated_formatting","subject":" Markdown ","operation":"OUTLINE"}`)
		case 4:
			checkFeedbackFinalRequest(t, body)
			checkFeedbackOutput(t, body, tools.SuggestionDuplicate)
			writeProjectFinal(w, "Existing suggestion found. Here is the outline.")
		default:
			t.Error("unexpected inference request")
			w.WriteHeader(400)
		}
	})

	runtime := t.TempDir()
	first, socket := startIPCDaemon(t, runtime, provider)
	client := dialIPCTestClient(t, socket, feedbackOwner)
	chat := client.createChat("Synthetic tool feedback")
	startFeedbackChat(client, chat)
	checkFeedbackAnswer(client, chat, "Suggestion recorded. Here is the outline.")
	var registered ipc.ListToolsResponse
	client.call(ipc.MsgListTools, ipc.ListToolsRequest{}, &registered)
	if len(registered.Tools) != 0 {
		t.Fatal("feedback created a runtime registration")
	}
	files, err := filepath.Glob(filepath.Join(data, "jay", "tool-feedback", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected a single private backlog, got %d, %v", len(files), err)
	}
	initial, err := os.ReadFile(files[0])
	if err != nil || string(initial) != "["+feedbackArgs+"]\n" {
		t.Fatalf("backlog did not contain only the canonical fields: %v", err)
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("backlog is not owner-private")
	}
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}

	_, socket = startIPCDaemon(t, runtime, provider)
	client = dialIPCTestClient(t, socket, feedbackOwner)
	chat = client.createChat("Independent synthetic feedback")
	startFeedbackChat(client, chat)
	checkFeedbackAnswer(client, chat, "Existing suggestion found. Here is the outline.")
	after, err := os.ReadFile(files[0])
	if err != nil || string(after) != string(initial) || requests.Load() != 4 {
		t.Fatal("retry after restart changed the backlog or inference count")
	}
}

func TestChatGPTFeedbackNoWriteAndFailureRecovery(t *testing.T) {
	for _, tc := range []struct {
		name         string
		requester    string
		optIn        string
		args         string
		storeFailure bool
		status       storage.RegistrationStatus
		wantRequests int32
		wantError    bool
	}{
		{name: "no call", requester: feedbackOwner, optIn: feedbackOwner, wantRequests: 1},
		{name: "wrong owner", requester: "other_owner", optIn: feedbackOwner, args: feedbackArgs, wantRequests: 1, wantError: true},
		{name: "disabled", requester: feedbackOwner, args: feedbackArgs, wantRequests: 1, wantError: true},
		{name: "suspended owner", requester: feedbackOwner, optIn: feedbackOwner, status: storage.RegistrationSuspended, wantRequests: 1},
		{name: "malformed contents", requester: feedbackOwner, optIn: feedbackOwner, args: `{"operation":"outline","subject":"private_payload","purpose":"repeated_formatting","benefit":"reduce_latency"}`, wantRequests: 2},
		{name: "store failure", requester: feedbackOwner, optIn: feedbackOwner, args: feedbackArgs, storeFailure: true, wantRequests: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			t.Setenv("XDG_DATA_HOME", data)
			t.Setenv("JAY_CHATGPT_FEEDBACK_OWNER", tc.optIn)
			t.Setenv("JAY_CHATGPT_FIXTURE_OWNER", "")
			inbox := filepath.Join(data, "jay", "tool-feedback")
			if tc.storeFailure {
				if err := os.MkdirAll(filepath.Dir(inbox), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(inbox, []byte("fixture obstructing a directory"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const answer = "The main answer is available."
			var requests atomic.Int32
			provider := newFeedbackProvider(t, func(w http.ResponseWriter, body suggestionRequest) {
				if requests.Add(1) == 1 {
					if tc.wantError || tc.status != 0 {
						if len(body.Tools) != 0 {
							t.Error("feedback definition was advertised without authorization")
						}
					} else {
						validateFeedbackDefinition(t, body)
					}
					if tc.args != "" {
						writeSuggestionCall(w, "call_suggestion", tc.args)
						return
					}
				} else {
					checkFeedbackFinalRequest(t, body)
					checkFeedbackOutput(t, body, tools.SuggestionUnavailable)
				}
				writeProjectFinal(w, answer)
			})
			_, socket := startIPCDaemon(t, t.TempDir(), provider)
			client := dialIPCTestClient(t, socket, tc.requester)
			chat := client.createChat("Synthetic feedback behavior")
			startFeedbackChat(client, chat)
			if tc.status != 0 {
				client.call(ipc.MsgUpdateRegistration, ipc.UpdateRegistrationRequest{Status: int(tc.status)}, nil)
			}
			if tc.wantError {
				client.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat})
				var response ipc.ResponseEnvelope
				if err := client.decoder.Decode(&response); err != nil || response.Status == 0 {
					t.Fatal("unauthorized function request was accepted")
				}
			} else {
				checkFeedbackAnswer(client, chat, answer)
			}
			if requests.Load() != tc.wantRequests {
				t.Fatalf("unexpected inference count: %d", requests.Load())
			}
			if tc.storeFailure {
				data, err := os.ReadFile(inbox)
				if err != nil || string(data) != "fixture obstructing a directory" {
					t.Fatal("failed inbox write changed the obstructing file")
				}
			} else if _, err := os.Stat(inbox); !os.IsNotExist(err) {
				t.Fatal("inactive or rejected feedback touched the backlog")
			}
		})
	}
}

func newFeedbackProvider(t *testing.T, handle func(http.ResponseWriter, suggestionRequest)) llm.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body suggestionRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/responses" ||
			r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer feedback-fixture-session" ||
			body.Model != llm.DefaultChatGPTModel || body.Store == nil || *body.Store || !body.Stream {
			t.Error("invalid fixture Responses request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		handle(w, body)
	}))
	t.Cleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return llm.NewChatGPTClient("", func(context.Context) (string, error) {
		return "feedback-fixture-session", nil
	}, fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.openai.com" {
			return nil, fmt.Errorf("unexpected feedback fixture destination")
		}
		request := r.Clone(r.Context())
		request.URL.Scheme, request.URL.Host = endpoint.Scheme, endpoint.Host
		return http.DefaultTransport.RoundTrip(request)
	}))
}

func validateFeedbackDefinition(t *testing.T, body suggestionRequest) {
	t.Helper()
	if len(body.Tools) != 1 || body.Tools[0].Name != tools.SuggestionNamespace ||
		len(body.Tools[0].Tools) != 1 || body.Tools[0].Tools[0].Name != tools.SuggestionFunction ||
		body.Choice != "auto" || body.Parallel == nil || *body.Parallel {
		t.Error("expected one voluntary, namespaced tool")
		return
	}
	function := body.Tools[0].Tools[0]
	if !function.Strict || len(function.Parameters.Required) != 4 || function.Parameters.AdditionalProperties == nil || *function.Parameters.AdditionalProperties {
		t.Error("feedback request schema was not strict")
	}
}

func writeSuggestionCall(w http.ResponseWriter, id, args string) {
	fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"function_call\",\"namespace\":\"jay_feedback\",\"name\":\"suggest_tool\",\"call_id\":%q,\"arguments\":%q,\"status\":\"completed\"}]}}\n\n", id, args)
}

func checkFeedbackOutput(t *testing.T, body suggestionRequest, expected string) {
	t.Helper()
	if len(body.Input) != 3 || body.Input[1].Type != "function_call" ||
		body.Input[2].Type != "function_call_output" || body.Input[2].CallID != "call_suggestion" ||
		body.Input[2].Output != tools.SuggestionOutput(expected) {
		t.Error("continuation did not carry the expected status and call ID")
	}
}

func checkFeedbackFinalRequest(t *testing.T, body suggestionRequest) {
	t.Helper()
	if len(body.Tools) != 0 || body.Choice != "none" || body.Parallel != nil {
		t.Error("final inference offered tools after the request budget was exhausted")
	}
}

func startFeedbackChat(client *ipcTestClient, chat string) {
	client.t.Helper()
	client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "Synthetic request for a Markdown outline."}, nil)
}

func checkFeedbackAnswer(client *ipcTestClient, chat, expected string) {
	client.t.Helper()
	var processed ipc.ProcessChatResponse
	client.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, &processed)
	var history ipc.GetMessagesResponse
	client.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chat}, &history)
	if processed.ProcessedMessage.Content != expected || len(history.Messages) != 2 || history.Messages[1] != processed.ProcessedMessage ||
		strings.Contains(history.Messages[1].Content, "call_suggestion") {
		client.t.Fatal("only the main answer should be persisted")
	}
}

func TestChatGPTFeedbackWithProjectReadsKeepsRequestLimit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limit  string
		repeat bool
	}{
		{name: "two reads and one suggestion", limit: "3"},
		{name: "existing request limit", limit: "2"},
		{name: "second suggestion rejected", limit: "3", repeat: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JAY_CHATGPT_FIXTURE_OWNER", feedbackOwner)
			t.Setenv("JAY_CHATGPT_FIXTURE_MAX_CALLS", tc.limit)
			t.Setenv("JAY_CHATGPT_FEEDBACK_OWNER", feedbackOwner)
			data := t.TempDir()
			t.Setenv("XDG_DATA_HOME", data)
			var calls atomic.Int32
			provider := newFeedbackProvider(t, func(w http.ResponseWriter, body suggestionRequest) {
				step := calls.Add(1)
				switch {
				case step <= 2:
					if len(body.Tools) != 2 || body.Tools[0].Name != tools.ReadOnlyFixtureNamespace ||
						body.Tools[1].Name != tools.SuggestionNamespace || body.Choice != "auto" {
						t.Error("project run did not advertise both authorized namespaces")
					}
				case step == 3 && tc.limit == "3":
					if len(body.Tools) != 1 || body.Tools[0].Name != tools.ReadOnlyFixtureNamespace || body.Choice != "auto" {
						t.Error("project run did not retain only the available read tools")
					}
				default:
					checkFeedbackFinalRequest(t, body)
				}
				switch step {
				case 1:
					writeProjectCall(w, tools.FixtureLookupFunction, "call_lookup", `{"name":"aurora"}`)
				case 2:
					writeSuggestionCall(w, "call_suggestion", feedbackArgs)
				case 3:
					if len(body.Input) != 6 || body.Input[5].Type != "function_call_output" ||
						body.Input[5].CallID != "call_suggestion" || body.Input[5].Output != tools.SuggestionOutput(tools.SuggestionRecorded) {
						t.Error("mixed run did not replay the suggestion result")
						w.WriteHeader(400)
						return
					}
					if tc.repeat {
						writeSuggestionCall(w, "call_other_suggestion", `{"operation":"outline","subject":"markdown","purpose":"repeated_formatting","benefit":"reduce_repeated_work"}`)
						return
					}
					id, ok := lookupIDFromReplay(t, &projectResponseRequest{Input: body.Input})
					if !ok {
						w.WriteHeader(400)
						return
					}
					writeProjectCall(w, tools.FixturePendingFunction, "call_pending", fmt.Sprintf(`{"project_id":%q}`, id))
				case 4:
					if len(body.Input) != 9 || body.Input[8].CallID != "call_pending" {
						t.Error("mixed run did not replay the second native read")
						w.WriteHeader(400)
						return
					}
					writeProjectFinal(w, "Both project reads completed.")
				default:
					t.Error("mixed run exceeded its request count")
					w.WriteHeader(400)
				}
			})

			_, socket := startIPCDaemon(t, t.TempDir(), provider)
			client := dialIPCTestClient(t, socket, feedbackOwner)
			chat := client.createChat("Synthetic mixed run")
			for _, tool := range []struct{ id, name string }{
				{tools.FixtureLookupID, tools.FixtureLookupName}, {tools.FixturePendingID, tools.FixturePendingName},
			} {
				client.call(ipc.MsgRegisterTool, ipc.RegisterToolRequest{ID: tool.id, Name: tool.name}, nil)
			}
			startFeedbackChat(client, chat)
			if tc.limit == "3" && !tc.repeat {
				checkFeedbackAnswer(client, chat, "Both project reads completed.")
				if calls.Load() != 4 {
					t.Fatalf("expected four total requests, got %d", calls.Load())
				}
			} else {
				client.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat})
				var response ipc.ResponseEnvelope
				reason := "overall request limit"
				if tc.repeat {
					reason = "suggestion limit"
				}
				if err := client.decoder.Decode(&response); err != nil || response.Status != ipc.ErrNotImplemented ||
					response.Error == nil || !strings.Contains(response.Error.Message, reason) || calls.Load() != 3 {
					t.Fatalf("mixed workflow exceeded the original request ceiling: %+v", response)
				}
			}
			files, err := filepath.Glob(filepath.Join(data, "jay", "tool-feedback", "*.json"))
			if err != nil || len(files) != 1 {
				t.Fatal("expected one inbox after the mixed run")
			}
			saved, err := os.ReadFile(files[0])
			if err != nil || string(saved) != "["+feedbackArgs+"]\n" {
				t.Fatal("mixed run wrote more than one suggestion")
			}
		})
	}
}

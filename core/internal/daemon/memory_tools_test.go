package daemon

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestDaemon_LocalMemorySearchAndReadStayInScope(t *testing.T) {
	_, socket := startIPCDaemon(t, t.TempDir(), llm.NewMockClient())
	owner := dialIPCTestClient(t, socket, "local_memory_owner")
	current := owner.createChat("Current synthetic chat")
	otherChat := owner.createChat("Other synthetic chat")
	setIndex(owner, true)
	text := "catalog marker current " + strings.Repeat("界", 550) + "source tail"
	currentMessage := createMemoryMessage(owner, current, text)
	crossChatMessage := createMemoryMessage(owner, otherChat, "catalog marker other chat")
	pendingMessage := createMemoryMessage(owner, current, "catalog marker pending")

	references := make(map[string]string)
	for _, episode := range searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true}).Episodes {
		references[episode.Source.MessageID] = episode.ID
		if episode.Source.MessageID != pendingMessage.ID {
			owner.call(ipc.MsgApproveMemory, ipc.MemoryByIDRequest{ID: episode.ID}, nil)
		}
	}
	note := saveMemory(owner, "Explicit topic", "catalog marker explicit note")

	search := ipc.SearchChatMemoryRequest{ChatID: current, Query: "catalog marker", Limit: 1}
	var first, second ipc.SearchChatMemoryResponse
	owner.call(ipc.MsgSearchChatMemory, search, &first)
	if len(first.Matches) != 1 || first.Next == "" {
		t.Fatalf("expected one catalog entry with a cursor: %+v", first)
	}
	search.Before = first.Next
	owner.call(ipc.MsgSearchChatMemory, search, &second)
	if len(second.Matches) != 1 || second.Next != "" {
		t.Fatalf("expected the remaining eligible entry: %+v", second)
	}
	seen := map[string]bool{}
	for _, entry := range append(first.Matches, second.Matches...) {
		if utf8.RuneCountInString(entry.Excerpt) > 160 {
			t.Fatal("search exceeded the catalog excerpt")
		}
		seen[entry.Reference] = true
	}
	if len(seen) != 2 || !seen[references[currentMessage.ID]] || !seen[note.ID] {
		t.Fatalf("unexpected memory search references: %+v", seen)
	}

	var narrowed ipc.SearchChatMemoryResponse
	owner.call(ipc.MsgSearchChatMemory, ipc.SearchChatMemoryRequest{
		ChatID: current, Topic: note.Topic, From: note.Start, To: note.End,
	}, &narrowed)
	if len(narrowed.Matches) != 1 || narrowed.Matches[0].Reference != note.ID {
		t.Fatalf("topic or period did not narrow the catalog: %+v", narrowed)
	}

	var read ipc.ReadChatMemoryResponse
	owner.call(ipc.MsgReadChatMemory, ipc.ReadChatMemoryRequest{
		ChatID: current, Reference: references[currentMessage.ID],
	}, &read)
	if read.Reference != references[currentMessage.ID] ||
		read.Excerpt != string([]rune(text)[:512]) || strings.Contains(read.Excerpt, "source tail") {
		t.Fatal("bounded reading did not return the expected excerpt")
	}

	for _, id := range []string{references[crossChatMessage.ID], references[pendingMessage.ID]} {
		expectLocalToolStatus(owner, ipc.MsgReadChatMemory, ipc.ReadChatMemoryRequest{ChatID: current, Reference: id}, ipc.ErrNotFound)
	}
	other := dialIPCTestClient(t, socket, "local_memory_guest")
	guestChat := other.createChat("Guest synthetic chat")
	expectLocalToolStatus(other, ipc.MsgReadChatMemory, ipc.ReadChatMemoryRequest{
		ChatID: guestChat, Reference: read.Reference,
	}, ipc.ErrNotFound)

	owner.call(ipc.MsgDeleteMessage, ipc.DeleteMessageRequest{MessageID: currentMessage.ID}, nil)
	expectLocalToolStatus(owner, ipc.MsgReadChatMemory, ipc.ReadChatMemoryRequest{
		ChatID: current, Reference: read.Reference,
	}, ipc.ErrNotFound)
}

type memoryToolProvider func(context.Context, []llm.Message, []tools.Definition) (*llm.Response, error)

func (f memoryToolProvider) GenerateContent(ctx context.Context, history []llm.Message, definitions []tools.Definition) (*llm.Response, error) {
	return f(ctx, history, definitions)
}

func TestDaemon_ModelHasNoLocalMemoryAccess(t *testing.T) {
	const prompt = "Compute a synthetic answer."
	const private = "private synthetic local note"
	provider := memoryToolProvider(func(_ context.Context, history []llm.Message, definitions []tools.Definition) (*llm.Response, error) {
		if len(definitions) != 0 || len(history) != 1 || len(history[0].Parts) != 1 || history[0].Parts[0].Text != prompt {
			t.Error("local memory or local tool definitions reached inference")
		}
		return &llm.Response{FunctionCalls: []llm.FunctionCall{{
			ID: "call_note", Name: "memory.save",
			Args: map[string]any{"topic": "Model note", "category": "work", "text": "Synthetically proposed note"},
		}}}, nil
	})
	_, socket := startIPCDaemon(t, t.TempDir(), provider)
	owner := dialIPCTestClient(t, socket, "tool_boundary_owner")
	chat := owner.createChat("Synthetic tool boundary")
	note := saveMemory(owner, "Local note", private)
	createMemoryMessage(owner, chat, prompt)
	expectLocalToolStatus(owner, ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, ipc.ErrNotImplemented)

	var page ipc.SearchChatMemoryResponse
	owner.call(ipc.MsgSearchChatMemory, ipc.SearchChatMemoryRequest{ChatID: chat}, &page)
	if len(page.Matches) != 1 || page.Matches[0].Reference != note.ID {
		t.Fatalf("inference changed the explicitly saved notes: %+v", page)
	}
}

func expectLocalToolStatus(client *ipcTestClient, kind ipc.MessageType, input any, code ipc.ErrorCode) {
	client.t.Helper()
	id := client.send(kind, input)
	var response ipc.ResponseEnvelope
	if err := client.decoder.Decode(&response); err != nil {
		client.t.Fatal(err)
	}
	if response.RequestID != id || response.Status != code {
		client.t.Fatalf("unexpected local response for %d: %+v", kind, response)
	}
}

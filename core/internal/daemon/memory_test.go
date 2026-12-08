package daemon

import (
	"strings"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestDaemon_MemoryNotesAndPaginationSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	first, socket := startIPCDaemon(t, dir, llm.NewMockClient())
	owner := dialIPCTestClient(t, socket, "memory_owner")
	registerMemoryClient(owner)

	const topic = "Build configurations"
	text := "Atlas toolchain: " + strings.Repeat("compile locally. ", 15) + "exact note ending"
	target := saveMemory(owner, topic, text)
	for range 21 {
		saveMemory(owner, topic, "Atlas toolchain: a similar synthetic note")
	}
	saveMemory(owner, "Deploy configurations", "Atlas toolchain: a different topic")

	other := dialIPCTestClient(t, socket, "another_owner")
	registerMemoryClient(other)
	saveMemory(other, topic, "Atlas toolchain: another owner's synthetic note")
	expectMissingMemory(other, ipc.MsgOpenMemory, target.ID)
	expectMissingMemory(other, ipc.MsgForgetMemory, target.ID)
	setIndex(owner, true)
	chatID := owner.createChat("Synthetic catalog")
	captured := createMemoryMessage(owner, chatID, "catalog entry before restart")
	pending := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true}).Episodes
	if len(pending) != 1 || pending[0].Source.MessageID != captured.ID {
		t.Fatalf("missing pre-restart candidate: %+v", pending)
	}
	owner.call(ipc.MsgApproveMemory, ipc.MemoryByIDRequest{ID: pending[0].ID}, nil)

	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	_, socket = startIPCDaemon(t, dir, llm.NewMockClient())
	owner = dialIPCTestClient(t, socket, owner.id)
	var persisted ipc.OpenMemoryResponse
	owner.call(ipc.MsgOpenMemory, ipc.MemoryByIDRequest{ID: pending[0].ID}, &persisted)
	if !persisted.Episode.Reviewed || persisted.Text != captured.Content {
		t.Fatalf("approved source did not survive restart: %+v", persisted)
	}
	createMemoryMessage(owner, chatID, "catalog entry after restart")
	if page := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true}); len(page.Episodes) != 1 {
		t.Fatalf("automatic index setting did not survive restart: %+v", page)
	}

	filter := ipc.SearchMemoryRequest{Category: "work", Topic: topic, Query: "Atlas toolchain"}
	firstPage := searchMemory(owner, filter)
	if len(firstPage.Episodes) != 20 || firstPage.Next == nil {
		t.Fatalf("expected first page of 20 with cursor, got %d, next=%+v", len(firstPage.Episodes), firstPage.Next)
	}
	filter.Before = firstPage.Next
	lastPage := searchMemory(owner, filter)
	if len(lastPage.Episodes) != 2 || lastPage.Next != nil {
		t.Fatalf("expected final page of 2, got %d, next=%+v", len(lastPage.Episodes), lastPage.Next)
	}
	seen := make(map[string]bool)
	for _, episode := range append(firstPage.Episodes, lastPage.Episodes...) {
		if seen[episode.ID] || episode.Topic != topic || episode.Source.NoteID != episode.ID || episode.Start == "" || episode.End != episode.Start {
			t.Fatalf("unexpected episode in paginated results: %+v", episode)
		}
		seen[episode.ID] = true
	}
	if !seen[target.ID] {
		t.Fatal("target note disappeared after restart")
	}
	if page := searchMemory(owner, ipc.SearchMemoryRequest{Query: "exact note ending"}); len(page.Episodes) != 0 {
		t.Fatalf("discovery matched data beyond the catalog excerpt: %+v", page)
	}
	inRange := searchMemory(owner, ipc.SearchMemoryRequest{
		Topic: topic, From: target.Start, To: target.End, Limit: 1,
	})
	if len(inRange.Episodes) != 1 || inRange.Episodes[0].Start != target.Start {
		t.Fatalf("timestamp range did not include its boundary: %+v", inRange)
	}
	if page := searchMemory(owner, ipc.SearchMemoryRequest{Topic: topic, To: "2000-01-01T00:00:00Z"}); len(page.Episodes) != 0 {
		t.Fatalf("timestamp range returned an out-of-range episode: %+v", page)
	}
	var opened ipc.OpenMemoryResponse
	owner.call(ipc.MsgOpenMemory, ipc.MemoryByIDRequest{ID: target.ID}, &opened)
	if opened.Text != text || len(opened.Episode.Summary) != 160 || strings.Contains(opened.Episode.Summary, "exact note ending") {
		t.Fatalf("expected exact source and short summary, got %+v", opened)
	}

	owner.call(ipc.MsgForgetMemory, ipc.MemoryByIDRequest{ID: target.ID}, nil)
	expectMissingMemory(owner, ipc.MsgOpenMemory, target.ID)
	page := searchMemory(owner, ipc.SearchMemoryRequest{Topic: topic, Limit: 50})
	for _, episode := range page.Episodes {
		if episode.ID == target.ID {
			t.Fatalf("forgotten note is still discoverable: %+v", episode)
		}
	}
}

func TestDaemon_MemoryIndexReviewAndRevocation(t *testing.T) {
	histories := make(chan []llm.Message, 1)
	provider := &llm.MockClient{ResponseFn: func(history []llm.Message) (*llm.Response, error) {
		histories <- history
		return &llm.Response{Text: "Fixture reply"}, nil
	}}
	_, socket := startIPCDaemon(t, t.TempDir(), provider)
	owner := dialIPCTestClient(t, socket, "memory_index_owner")
	chat := owner.createChat("Synthetic warehouse")
	createMemoryMessage(owner, chat, "message from before opt in")
	setIndex(owner, true)
	message := createMemoryMessage(owner, chat, "atlas warehouse shelf A")
	otherMessage := createMemoryMessage(owner, chat, "boreal warehouse shelf B")
	queue := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true, Query: "warehouse"})
	if len(queue.Episodes) != 2 {
		t.Fatalf("expected only the two post-opt-in candidates, got %+v", queue)
	}
	atlas := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true, Query: "shelf A"}).Episodes
	if len(atlas) != 1 || atlas[0].Reviewed || atlas[0].Source.ChatID != chat ||
		atlas[0].Source.MessageID != message.ID || atlas[0].Source.SequenceNo != message.SequenceNo {
		t.Fatalf("pending hit pointed at the wrong source: %+v", atlas)
	}
	if page := searchMemory(owner, ipc.SearchMemoryRequest{Query: "shelf A"}); len(page.Episodes) != 0 {
		t.Fatalf("pending hit became discoverable without review: %+v", page)
	}

	episode := atlas[0]
	owner.call(ipc.MsgApproveMemory, ipc.MemoryByIDRequest{ID: episode.ID}, nil)
	approved := searchMemory(owner, ipc.SearchMemoryRequest{Category: "conversation", Query: "shelf A"}).Episodes
	if len(approved) != 1 || !approved[0].Reviewed || approved[0].ID != episode.ID {
		t.Fatalf("approved memory was not discoverable: %+v", approved)
	}
	other := dialIPCTestClient(t, socket, "memory_other_client")
	registerMemoryClient(other)
	expectMissingMemory(other, ipc.MsgOpenMemory, episode.ID)
	expectMissingMemory(other, ipc.MsgApproveMemory, episode.ID)
	expectMissingMemory(other, ipc.MsgForgetMemory, episode.ID)
	if page := searchMemory(other, ipc.SearchMemoryRequest{Query: "shelf A"}); len(page.Episodes) != 0 {
		t.Fatalf("different owner discovered a source: %+v", page)
	}
	var opened ipc.OpenMemoryResponse
	owner.call(ipc.MsgOpenMemory, ipc.MemoryByIDRequest{ID: episode.ID}, &opened)
	if opened.Text != message.Content {
		t.Fatalf("opened the wrong source: %+v", opened)
	}

	note := saveMemory(owner, "Synthetic fixture", "private durable fixture")
	session := owner.createChat("Independent session")
	createMemoryMessage(owner, session, "current session only")
	owner.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: session}, nil)
	if history := await(t, histories); len(history) != 1 || len(history[0].Parts) != 1 || history[0].Parts[0].Text != "current session only" {
		t.Fatalf("provider received data outside the current conversation: %+v", history)
	}

	owner.call(ipc.MsgDeleteMessage, ipc.DeleteMessageRequest{MessageID: message.ID}, nil)
	expectMissingMemory(owner, ipc.MsgOpenMemory, episode.ID)
	if page := searchMemory(owner, ipc.SearchMemoryRequest{Query: "shelf A"}); len(page.Episodes) != 0 {
		t.Fatalf("deleted source remained searchable: %+v", page)
	}
	boreal := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true, Query: "shelf B"}).Episodes
	if len(boreal) != 1 || boreal[0].Source.MessageID != otherMessage.ID {
		t.Fatalf("missing second pending source: %+v", boreal)
	}
	owner.call(ipc.MsgUpdateMessage, ipc.UpdateMessageRequest{MessageID: otherMessage.ID, NewContent: "replacement"}, nil)
	expectMissingMemory(owner, ipc.MsgOpenMemory, boreal[0].ID)
	sessionCandidates := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true, Query: "current session only"}).Episodes
	if len(sessionCandidates) != 1 {
		t.Fatalf("expected one user candidate and no assistant candidate: %+v", sessionCandidates)
	}
	owner.call(ipc.MsgApproveMemory, ipc.MemoryByIDRequest{ID: sessionCandidates[0].ID}, nil)

	setIndex(owner, false)
	expectMissingMemory(owner, ipc.MsgOpenMemory, sessionCandidates[0].ID)
	owner.call(ipc.MsgOpenMemory, ipc.MemoryByIDRequest{ID: note.ID}, &opened)
	if opened.Text != "private durable fixture" {
		t.Fatalf("disabling automatic indexing affected an explicit note: %+v", opened)
	}
	setIndex(owner, true)
	if page := searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true}); len(page.Episodes) != 0 {
		t.Fatalf("re-enabling indexing backfilled messages: %+v", page)
	}
	message = createMemoryMessage(owner, chat, "chat deletion fixture")
	queue = searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true, Query: "chat deletion fixture"})
	if len(queue.Episodes) != 1 || queue.Episodes[0].Source.MessageID != message.ID {
		t.Fatalf("missing post-reenable candidate: %+v", queue)
	}
	owner.call(ipc.MsgDeleteChat, ipc.DeleteChatRequest{ChatID: chat}, nil)
	expectMissingMemory(owner, ipc.MsgOpenMemory, queue.Episodes[0].ID)
}

func registerMemoryClient(client *ipcTestClient) {
	client.t.Helper()
	client.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{ClientID: client.id}, nil)
}

func saveMemory(client *ipcTestClient, topic, text string) ipc.MemoryEpisode {
	client.t.Helper()
	var episode ipc.MemoryEpisode
	client.call(ipc.MsgSaveMemory, ipc.SaveMemoryRequest{Category: "work", Topic: topic, Text: text}, &episode)
	return episode
}

func searchMemory(client *ipcTestClient, query ipc.SearchMemoryRequest) ipc.SearchMemoryResponse {
	client.t.Helper()
	var result ipc.SearchMemoryResponse
	client.call(ipc.MsgSearchMemory, query, &result)
	return result
}

func createMemoryMessage(client *ipcTestClient, chat, text string) ipc.MessageDTO {
	client.t.Helper()
	var result ipc.CreateMessageResponse
	client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: text}, &result)
	return result.CreatedMessage
}

func setIndex(client *ipcTestClient, enabled bool) {
	client.t.Helper()
	client.call(ipc.MsgSetMemoryIndex, ipc.SetMemoryPreferenceRequest{Enabled: &enabled}, nil)
}

func expectMissingMemory(client *ipcTestClient, method ipc.MessageType, id string) {
	client.t.Helper()
	requestID := client.send(method, ipc.MemoryByIDRequest{ID: id})
	var response ipc.ResponseEnvelope
	if err := client.decoder.Decode(&response); err != nil {
		client.t.Fatal(err)
	}
	if response.RequestID != requestID || response.Type != method || response.Status != ipc.ErrNotFound {
		client.t.Fatalf("RPC %d returned %+v, want not found", method, response)
	}
}

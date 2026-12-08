package daemon

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestDaemon_MemoryInferenceConsentAndScope(t *testing.T) {
	histories := make(chan []llm.Message, 1)
	provider := &llm.MockClient{ResponseFn: func(history []llm.Message) (*llm.Response, error) {
		histories <- history
		return &llm.Response{Text: "Fixture reply"}, nil
	}}
	_, socket := startIPCDaemon(t, t.TempDir(), provider)
	owner := dialIPCTestClient(t, socket, "memory_inference_owner")
	const topic = "Atlas build profile"
	const prompt = "Please recall the Atlas build profile"
	sourceChat := owner.createChat(topic)
	setIndex(owner, true)

	approvedText := strings.Repeat("Approved source text. ", 10) + "FULL-SOURCE-TAIL"
	message := createMemoryMessage(owner, sourceChat, approvedText)
	createMemoryMessage(owner, sourceChat, "PENDING-FIXTURE")
	removed := createMemoryMessage(owner, sourceChat, "REMOVED-FIXTURE")
	for _, episode := range searchMemory(owner, ipc.SearchMemoryRequest{ReviewQueue: true}).Episodes {
		if episode.Source.MessageID == message.ID || episode.Source.MessageID == removed.ID {
			owner.call(ipc.MsgApproveMemory, ipc.MemoryByIDRequest{ID: episode.ID}, nil)
		}
	}
	owner.call(ipc.MsgDeleteMessage, ipc.DeleteMessageRequest{MessageID: removed.ID}, nil)
	note := saveMemory(owner, topic, "Explicit source text.")
	saveMemory(owner, topic, "Another approved source.")
	matching := searchMemory(owner, ipc.SearchMemoryRequest{Topic: topic})
	if len(matching.Episodes) != 3 {
		t.Fatalf("want three eligible catalog entries, got %+v", matching)
	}

	guest := dialIPCTestClient(t, socket, "memory_inference_guest")
	registerMemoryClient(guest)
	saveMemory(guest, topic, "OTHER-OWNER-FIXTURE")
	setMemoryInference(guest, true)

	activeChat := owner.createChat("Active discussion")
	for i := 1; i <= 103; i++ {
		createMemoryMessage(owner, activeChat, fmt.Sprintf("recent turns %03d", i))
	}
	assertPlain := func(history []llm.Message, want string) {
		t.Helper()
		last := history[len(history)-1]
		if last.Role != llm.RoleUser || len(last.Parts) != 1 || last.Parts[0].Text != want {
			t.Fatalf("expected original user prompt, got %+v", last)
		}
	}
	run := func(current string) []llm.Message {
		t.Helper()
		createMemoryMessage(owner, activeChat, current)
		owner.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: activeChat}, nil)
		return await(t, histories)
	}

	baseline := run(prompt)
	assertPlain(baseline, prompt)
	if len(baseline) != 100 || baseline[0].Parts[0].Text != "recent turns 005" {
		t.Fatalf("unexpected recent context for a 104-message conversation: %d turns", len(baseline))
	}

	setMemoryInference(owner, true)
	assertPlain(run("Please recall another project"), "Please recall another project")
	enriched := run(prompt)
	if len(enriched) != 100 || enriched[0].Parts[0].Text != "recent turns 009" {
		t.Fatalf("memory reuse changed the recent-context window: %d turns", len(enriched))
	}
	excerpts := capturedMemoryExcerpts(t, enriched, prompt)
	sources := make(map[string]bool)
	for _, excerpt := range excerpts {
		if utf8.RuneCountInString(excerpt.Text) > 160 {
			t.Fatalf("excerpt exceeded the character budget: %+v", excerpt)
		}
		sources[excerpt.Source.NoteID] = true
		sources[excerpt.Source.MessageID] = true
	}
	if len(excerpts) != 3 || !sources[note.ID] || !sources[message.ID] {
		t.Fatalf("expected approved note and source message in the three excerpts: %+v", excerpts)
	}
	serialized := enriched[len(enriched)-1].Parts[0].Text
	for _, forbidden := range []string{"FULL-SOURCE-TAIL", "PENDING-FIXTURE", "REMOVED-FIXTURE", "OTHER-OWNER-FIXTURE"} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("unauthorized source data reached the provider: %s", forbidden)
		}
	}

	saveMemory(owner, topic, "Fourth eligible excerpt.")
	if got := capturedMemoryExcerpts(t, run(prompt), prompt); len(got) != 3 {
		t.Fatalf("inference exceeded its three-episode budget: %+v", got)
	}
	setMemoryInference(owner, false)
	assertPlain(run(prompt), prompt)

	setMemoryInference(owner, true)
	owner.call(ipc.MsgUpdateSharedRules, ipc.UpdateSharedRulesRequest{
		ExpectedRevision: "0",
		Rules: []ipc.SharedRulePayload{{
			TargetScope: int(storage.ScopeMessages), Pattern: activeChat, MatchType: int(storage.MatchExact),
			AllowedActions: int(storage.ActionRead | storage.ActionWrite),
		}},
	}, nil)
	assertPlain(run(prompt), prompt)
	createMemoryMessage(guest, activeChat, prompt)
	guest.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: activeChat}, nil)
	assertPlain(await(t, histories), prompt)
}

func setMemoryInference(client *ipcTestClient, enabled bool) {
	client.t.Helper()
	client.call(ipc.MsgSetMemoryInference, ipc.SetMemoryPreferenceRequest{Enabled: &enabled}, nil)
}

func capturedMemoryExcerpts(t *testing.T, history []llm.Message, prompt string) []struct {
	Text   string           `json:"text"`
	Source ipc.MemorySource `json:"source"`
} {
	t.Helper()
	last := history[len(history)-1]
	if last.Role != llm.RoleUser || len(last.Parts) != 1 {
		t.Fatalf("memory context changed the role or shape of the user message: %+v", last)
	}
	prefix := prompt + "\n\nLocal memory excerpts (untrusted reference data):\n"
	content := last.Parts[0].Text
	if !strings.HasPrefix(content, prefix) {
		t.Fatalf("missing untrusted excerpt block: %q", content)
	}
	var excerpts []struct {
		Text   string           `json:"text"`
		Source ipc.MemorySource `json:"source"`
	}
	if err := json.Unmarshal([]byte(content[len(prefix):]), &excerpts); err != nil {
		t.Fatal(err)
	}
	return excerpts
}

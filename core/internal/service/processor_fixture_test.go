package service

import (
	"context"
	"errors"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
)

type countedFixture struct {
	*tools.ReadOnlyFixture
	calls int
}

func (f *countedFixture) Execute(ctx context.Context, req tools.Request) (tools.Result, error) {
	f.calls++
	return f.ReadOnlyFixture.Execute(ctx, req)
}

func TestReadOnlyFixtureDenialsNeverReachToolBus(t *testing.T) {
	client := &mockLLMClient{response: &llm.Response{Text: "Fixture final answer"}}
	processor, _, chats, registrations, _, _, _, catalog, _ := setupTestProcessorService(t, client)
	ctx := t.Context()
	if _, err := registrations.RegisterClient(ctx, "owner", ""); err != nil {
		t.Fatal(err)
	}
	chat, err := chats.CreateChat(ctx, "owner", "Synthetic fixture chat", "")
	if err != nil {
		t.Fatal(err)
	}
	native, err := tools.NewReadOnlyFixture()
	if err != nil {
		t.Fatal(err)
	}
	counted := &countedFixture{ReadOnlyFixture: native}
	provider := tools.NewNativeProvider()
	provider.RegisterTool(counted)
	bus := tools.NewToolBus()
	bus.RegisterProvider(provider)
	if err := processor.EnableReadOnlyToolFixture("owner", bus, DefaultFixtureToolLimit); err != nil {
		t.Fatal(err)
	}
	definitions := []tools.Definition{native.Describe()}
	valid := llm.FunctionCall{ID: "call_fixture", Name: tools.ReadOnlyFixtureName, Args: map[string]any{}}

	if _, err := processor.completeFixture(ctx, client, "owner", chat, nil, definitions, &llm.Response{FunctionCalls: []llm.FunctionCall{valid}}); !errors.Is(err, ErrToolExecutionUnavailable) {
		t.Fatal("an unregistered fixture was accepted")
	}
	if err := catalog.Register(storage.Tool{ID: tools.ReadOnlyFixtureID, Name: tools.ReadOnlyFixtureName, RegistrationID: "owner"}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		requester string
		calls     []llm.FunctionCall
	}{
		{"wrong owner", "guest", []llm.FunctionCall{valid}},
		{"unknown function", "owner", []llm.FunctionCall{{ID: valid.ID, Name: "another_tool", Args: valid.Args}}},
		{"invalid arguments", "owner", []llm.FunctionCall{{ID: valid.ID, Name: valid.Name, Args: map[string]any{"path": "synthetic"}}}},
		{"null arguments", "owner", []llm.FunctionCall{{ID: valid.ID, Name: valid.Name}}},
		{"invalid call ID", "owner", []llm.FunctionCall{{ID: "invalid", Name: valid.Name, Args: valid.Args}}},
		{"two calls", "owner", []llm.FunctionCall{valid, valid}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := processor.completeFixture(ctx, client, tc.requester, chat, nil, definitions, &llm.Response{FunctionCalls: tc.calls}); !errors.Is(err, ErrToolExecutionUnavailable) {
				t.Fatalf("expected fixture denial, got %v", err)
			}
			if counted.calls != 0 {
				t.Fatal("denied request reached the native tool")
			}
		})
	}

	for _, status := range []storage.RegistrationStatus{storage.RegistrationInactive, storage.RegistrationSuspended} {
		if _, err := registrations.UpdateRegistration(ctx, "owner", "owner", status, ""); err != nil {
			t.Fatal(err)
		}
		if got := processor.fixtureDefinitions("owner", chat); len(got) != 0 {
			t.Fatalf("registration status %d received a fixture definition", status)
		}
		if _, err := processor.completeFixture(ctx, client, "owner", chat, nil, definitions, &llm.Response{FunctionCalls: []llm.FunctionCall{valid}}); !errors.Is(err, ErrToolExecutionUnavailable) {
			t.Fatalf("registration status %d dispatch result: %v", status, err)
		}
	}
	if counted.calls != 0 {
		t.Fatal("inactive registrations reached the native tool")
	}

	if _, err := registrations.UpdateRegistration(ctx, "owner", "owner", storage.RegistrationActive, ""); err != nil {
		t.Fatal(err)
	}
	if got := processor.fixtureDefinitions("owner", chat); len(got) != 1 || got[0].Name != tools.ReadOnlyFixtureName {
		t.Fatalf("active registration received definitions: %+v", got)
	}
	if _, err := processor.completeFixture(ctx, client, "owner", chat, nil, definitions, &llm.Response{FunctionCalls: []llm.FunctionCall{valid}}); err != nil {
		t.Fatal(err)
	}
	if counted.calls != 1 {
		t.Fatalf("expected one call for the active owner, got %d", counted.calls)
	}

	if err := catalog.UpdateStatus(tools.ReadOnlyFixtureID, storage.ToolDisabled); err != nil {
		t.Fatal(err)
	}
	if got := processor.continuationToolDefinitions("owner", chat.ID, definitions, false); len(got) != 0 {
		t.Fatalf("disabled tool offered for continuation: %+v", got)
	}
	if _, err := processor.completeFixture(ctx, client, "owner", chat, nil, definitions, &llm.Response{FunctionCalls: []llm.FunctionCall{valid}}); !errors.Is(err, ErrToolExecutionUnavailable) {
		t.Fatalf("disabled tool dispatch result: %v", err)
	}
	if counted.calls != 1 {
		t.Fatal("disabled tool reached the executor")
	}
}

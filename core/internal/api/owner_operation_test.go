package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestOwnerOperationChecksRegistrationAndCancellation(t *testing.T) {
	router, registrations := setupTestRPCEnvironment(t)
	for _, id := range []string{"active_owner", "suspended_owner"} {
		if _, err := registrations.RegisterClient(t.Context(), id, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registrations.UpdateRegistration(t.Context(), "suspended_owner", "suspended_owner", storage.RegistrationSuspended, ""); err != nil {
		t.Fatal(err)
	}

	const note = "Synthetic note"
	calls := 0
	registerOwnerOperation(router, registrations, ipc.MsgSaveMemory, func(_ context.Context, owner string, input ipc.SaveMemoryRequest) (ipc.MemoryEpisode, error) {
		calls++
		if owner != "active_owner" || input.Text != note {
			t.Errorf("unexpected typed call: owner=%q, input=%+v", owner, input)
		}
		return ipc.MemoryEpisode{Summary: input.Text}, nil
	})
	dispatch := func(ctx context.Context, owner string) *ipc.ResponseEnvelope {
		t.Helper()
		request, err := ipc.NewRequestEnvelope(ipc.MsgSaveMemory, owner, ipc.SaveMemoryRequest{Text: note})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		return router.DispatchEnvelope(ctx, raw)
	}

	active := dispatch(t.Context(), "active_owner")
	var episode ipc.MemoryEpisode
	if active.Status != ipc.ErrSuccess || ipc.UnmarshalPayload(active.Payload, &episode) != nil || episode.Summary != note {
		t.Fatalf("active operation did not return its typed result: %+v", active)
	}
	if suspended := dispatch(t.Context(), "suspended_owner"); suspended.Status != ipc.ErrNotFound {
		t.Fatalf("unexpected suspended owner response: %+v", suspended)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if canceled := dispatch(ctx, "active_owner"); canceled.Status == ipc.ErrSuccess || canceled.Error == nil ||
		canceled.Error.Message != context.Canceled.Error() {
		t.Fatalf("unexpected canceled operation response: %+v", canceled)
	}
	if calls != 1 {
		t.Fatalf("expected one service call, got %d", calls)
	}
}

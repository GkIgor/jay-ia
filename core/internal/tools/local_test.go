package tools

import (
	"context"
	"errors"
	"testing"
)

func TestCanceledLocalToolDoesNotRun(t *testing.T) {
	bus := NewToolBus()
	provider := NewNativeProvider()
	called := false
	provider.RegisterTool(NewLocalTool(Definition{Name: "local.fixture"}, func(_ context.Context, _ string, _ struct{}) (struct{}, error) {
		called = true
		return struct{}{}, nil
	}))
	bus.RegisterProvider(provider)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := ExecuteLocal(ctx, bus, "local.fixture", "fixture-owner", struct{}{}); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("canceled local tool reached the executor: called=%t, err=%v", called, err)
	}
}

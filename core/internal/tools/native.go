package tools

import (
	"context"
	"sync"
)

type NativeProvider struct {
	mu    sync.RWMutex
	tools []Tool
}

func NewNativeProvider() *NativeProvider {
	return &NativeProvider{
		tools: make([]Tool, 0),
	}
}

func (np *NativeProvider) Name() string {
	return "native"
}

func (np *NativeProvider) RegisterTool(t Tool) {
	np.mu.Lock()
	defer np.mu.Unlock()
	np.tools = append(np.tools, t)
}

func (np *NativeProvider) ListTools(ctx context.Context) ([]Tool, error) {
	np.mu.RLock()
	defer np.mu.RUnlock()

	list := make([]Tool, len(np.tools))
	copy(list, np.tools)
	return list, nil
}

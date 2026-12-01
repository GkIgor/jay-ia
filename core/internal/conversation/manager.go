package conversation

import (
	"sync"

	"github.com/GkIgor/jay-ia/core/internal/llm"
)

type Manager struct {
	mu      sync.RWMutex
	history []llm.Message
}

func NewManager() *Manager {
	return &Manager{
		history: make([]llm.Message, 0),
	}
}

func (m *Manager) GetHistory() []llm.Message {
	m.mu.RLock()
	defer m.mu.RUnlock()

	historyCopy := make([]llm.Message, len(m.history))
	copy(historyCopy, m.history)
	return historyCopy
}

func (m *Manager) AddUserMessage(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.history = append(m.history, llm.Message{
		Role: llm.RoleUser,
		Parts: []llm.Part{
			{Text: text},
		},
	})
}

func (m *Manager) AddModelMessage(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.history = append(m.history, llm.Message{
		Role: llm.RoleModel,
		Parts: []llm.Part{
			{Text: text},
		},
	})
}

func (m *Manager) AddFunctionCall(id string, name string, args map[string]interface{}, metadata map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.history = append(m.history, llm.Message{
		Role: llm.RoleModel,
		Parts: []llm.Part{
			{
				FunctionCall: &llm.FunctionCall{
					ID:       id,
					Name:     name,
					Args:     args,
					Metadata: metadata,
				},
				Metadata: metadata,
			},
		},
	})
}

func (m *Manager) AddFunctionResponse(id string, name string, response interface{}) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.history = append(m.history, llm.Message{
		Role: llm.RoleFunction,
		Parts: []llm.Part{
			{
				FunctionResp: &llm.FunctionResponse{
					ID:       id,
					Name:     name,
					Response: response,
				},
			},
		},
	})
}

func (m *Manager) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history = make([]llm.Message, 0)
}

package tools

import (
	"context"
)

type Parameter struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

type Definition struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Parameters  []Parameter `json:"parameters,omitempty"`
	Permissions []string    `json:"permissions,omitempty"`
}

type Result struct {
	Success bool   `json:"success"`
	Output  any    `json:"output,omitempty"`
	Error   string `json:"error,omitempty"`
}

type ProgressState string

const (
	ProgressStarted  ProgressState = "started"
	ProgressRunning  ProgressState = "running"
	ProgressFinished ProgressState = "finished"
)

type ProgressUpdate struct {
	State   ProgressState `json:"state"`
	Percent float64       `json:"percent,omitempty"`
	Message string        `json:"message,omitempty"`
}

type Request struct {
	Args     map[string]any
	Progress chan<- ProgressUpdate
}

type Tool interface {
	Describe() Definition
	Execute(ctx context.Context, req Request) (Result, error)
}

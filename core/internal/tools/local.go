package tools

import (
	"context"
	"errors"
)

const localInvocationKey = "local_invocation"

type localInvocation[Input any] struct {
	owner string
	input Input
}

type localTool[Input, Output any] struct {
	definition Definition
	run        func(context.Context, string, Input) (Output, error)
}

func NewLocalTool[Input, Output any](definition Definition, run func(context.Context, string, Input) (Output, error)) Tool {
	return localTool[Input, Output]{definition: definition, run: run}
}

func (t localTool[Input, Output]) Describe() Definition {
	return t.definition
}

func (t localTool[Input, Output]) Execute(ctx context.Context, request Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	invocation, ok := request.Args[localInvocationKey].(localInvocation[Input])
	if !ok || invocation.owner == "" {
		return Result{}, errors.New("local tool requires an owner-bound invocation")
	}
	output, err := t.run(ctx, invocation.owner, invocation.input)
	if err != nil {
		return Result{}, err
	}
	return Result{Success: true, Output: output}, nil
}

func ExecuteLocal[Input any](ctx context.Context, bus *ToolBus, name, owner string, input Input) (Result, error) {
	return bus.Execute(ctx, name, Request{Args: map[string]any{
		localInvocationKey: localInvocation[Input]{owner: owner, input: input},
	}})
}

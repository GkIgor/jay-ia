package planner

import (
	"context"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/tools"
)

type LLMPlanner struct {
	llmClient     llm.Client
	toolBus       *tools.ToolBus
	simplePlanner *SimplePlanner
}

func NewLLMPlanner(client llm.Client, toolBus *tools.ToolBus) *LLMPlanner {
	return &LLMPlanner{
		llmClient:     client,
		toolBus:       toolBus,
		simplePlanner: NewSimplePlanner(),
	}
}

func (p *LLMPlanner) Plan(ctx context.Context, input string, planCtx PlanningContext) (*Plan, error) {
	trimmed := strings.TrimSpace(input)

	if strings.HasPrefix(trimmed, "/chat ") {
		input = strings.TrimPrefix(trimmed, "/chat ")
	} else if strings.HasPrefix(trimmed, "/") {

		return p.simplePlanner.Plan(ctx, input, planCtx)
	}

	availableTools := p.toolBus.ListAvailableTools()

	llmResp, err := p.llmClient.GenerateContent(ctx, planCtx.History, availableTools)
	if err != nil {
		return nil, err
	}

	return BuildPlan(llmResp), nil
}

func BuildPlan(resp *llm.Response) *Plan {
	if resp == nil {
		return &Plan{}
	}

	var steps []Step

	for _, fc := range resp.FunctionCalls {
		steps = append(steps, Step{
			Type: StepToolExecute,
			Params: map[string]any{
				"id":       fc.ID,
				"tool":     fc.Name,
				"args":     fc.Args,
				"metadata": fc.Metadata,
			},
		})
	}

	if resp.Text != "" {
		steps = append(steps, Step{
			Type: StepRespond,
			Params: map[string]any{
				"text": resp.Text,
			},
		})
	}

	return &Plan{Steps: steps}
}

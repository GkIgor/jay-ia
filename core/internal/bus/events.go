package bus

type Event interface {
	EventName() string
}

type StateChangedEvent struct {
	NewState string
}

func (e StateChangedEvent) EventName() string { return "state.changed" }

type AnimationPlayEvent struct {
	Animation string
}

func (e AnimationPlayEvent) EventName() string { return "animation.play" }

type ToolProgressEvent struct {
	ToolName string
	State    string
	Percent  float64
	Message  string
}

func (e ToolProgressEvent) EventName() string { return "tool.progress" }

type ToolCompletedEvent struct {
	ToolName string
	Success  bool
	Output   any
	Error    string
}

func (e ToolCompletedEvent) EventName() string { return "tool.completed" }

type PermissionRequestedEvent struct {
	RequestID  string
	Permission string
	Prompt     string
}

func (e PermissionRequestedEvent) EventName() string { return "permission.request" }

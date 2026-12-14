package ipc

// ChatLatencyTag is optional metadata on Save and ProcessChat envelopes.
type ChatLatencyTag struct {
	Token string `json:"token"`
	Retry bool   `json:"retry,omitempty"`
}

// ChatLatencyReport describes one completed desktop measurement.
type ChatLatencyReport struct {
	Token           string `json:"token"`
	Outcome         string `json:"outcome"`
	ElapsedMS       *int   `json:"elapsed_ms"`
	SaveRPCMS       *int   `json:"save_rpc_ms,omitempty"`
	GenerationRPCMS *int   `json:"generation_rpc_ms,omitempty"`
	UIFrameMS       *int   `json:"ui_frame_ms,omitempty"`
}

type ChatLatencyResponse struct {
	Accepted bool `json:"accepted"`
}

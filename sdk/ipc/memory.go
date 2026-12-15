package ipc

type MemorySource struct {
	Kind       string `json:"kind"`
	NoteID     string `json:"note_id,omitempty"`
	ChatID     string `json:"chat_id,omitempty"`
	MessageID  string `json:"message_id,omitempty"`
	SequenceNo int    `json:"sequence_no,omitempty"`
}

type MemoryEpisode struct {
	ID       string       `json:"id"`
	Category string       `json:"category"`
	Topic    string       `json:"topic"`
	Start    string       `json:"start"`
	End      string       `json:"end"`
	Summary  string       `json:"summary"`
	Reviewed bool         `json:"reviewed"`
	Source   MemorySource `json:"source"`
}

type SaveMemoryRequest struct {
	Category string `json:"category"`
	Topic    string `json:"topic"`
	Text     string `json:"text"`
}

type MemoryCursor struct {
	Time string `json:"time"`
	ID   string `json:"id"`
}

type SearchMemoryRequest struct {
	Category    string        `json:"category,omitempty"`
	Topic       string        `json:"topic,omitempty"`
	Query       string        `json:"query,omitempty"`
	From        string        `json:"from,omitempty"`
	To          string        `json:"to,omitempty"`
	ReviewQueue bool          `json:"review_queue,omitempty"`
	Limit       int           `json:"limit,omitempty"`
	Before      *MemoryCursor `json:"before,omitempty"`
}

type SearchMemoryResponse struct {
	Episodes []MemoryEpisode `json:"episodes"`
	Next     *MemoryCursor   `json:"next,omitempty"`
}

type MemoryByIDRequest struct {
	ID string `json:"id"`
}

type OpenMemoryResponse struct {
	Episode MemoryEpisode `json:"episode"`
	Text    string        `json:"text"`
}

type SetMemoryPreferenceRequest struct {
	Enabled *bool `json:"enabled"`
}

type SearchChatMemoryRequest struct {
	ChatID string `json:"chat_id"`
	Topic  string `json:"topic,omitempty"`
	Query  string `json:"query,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Before string `json:"before,omitempty"`
}

type ChatMemoryMatch struct {
	Reference  string `json:"reference"`
	Topic      string `json:"topic"`
	RecordedAt string `json:"recorded_at"`
	Excerpt    string `json:"excerpt"`
}

type SearchChatMemoryResponse struct {
	Matches []ChatMemoryMatch `json:"matches"`
	Next    string            `json:"next,omitempty"`
}

type ReadChatMemoryRequest struct {
	ChatID    string `json:"chat_id"`
	Reference string `json:"reference"`
}

type ReadChatMemoryResponse struct {
	Reference string `json:"reference"`
	Excerpt   string `json:"excerpt"`
}

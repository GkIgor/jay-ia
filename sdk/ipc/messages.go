package ipc

type RegistrationDTO struct {
	ID           string `json:"id"`
	Status       int    `json:"status"`
	MetadataJSON string `json:"metadata_json,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

type ChatDTO struct {
	ID                  string     `json:"id"`
	OwnerRegistrationID string     `json:"owner_registration_id"`
	Title               string     `json:"title"`
	Status              ChatStatus `json:"status"`
	IsOwner             bool       `json:"is_owner,omitempty"`
	MetadataJSON        string     `json:"metadata_json,omitempty"`
	CreatedAt           string     `json:"created_at,omitempty"`
	UpdatedAt           string     `json:"updated_at,omitempty"`
}

type MessageDTO struct {
	ID           string             `json:"id"`
	ChatID       string             `json:"chat_id"`
	AuthorType   AuthorType         `json:"author_type"`
	AuthorID     string             `json:"author_id"`
	Role         MessageRole        `json:"role"`
	Content      string             `json:"content"`
	ContentType  MessageContentType `json:"content_type"`
	Status       MessageStatus      `json:"status"`
	SequenceNo   int                `json:"sequence_no"`
	MetadataJSON string             `json:"metadata_json,omitempty"`
	CreatedAt    string             `json:"created_at,omitempty"`
	UpdatedAt    string             `json:"updated_at,omitempty"`
}

type ToolDTO struct {
	ID             string     `json:"id"`
	RegistrationID string     `json:"registration_id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	Version        string     `json:"version"`
	SchemaJSON     string     `json:"schema_json,omitempty"`
	Status         ToolStatus `json:"status"`
	CreatedAt      string     `json:"created_at,omitempty"`
	UpdatedAt      string     `json:"updated_at,omitempty"`
}

type RegisterClientRequest struct {
	ClientID string `json:"client_id"`
	Metadata string `json:"metadata,omitempty"`
}

type RegisterClientResponse struct {
	Registration RegistrationDTO `json:"registration"`
	ChatLatency  bool            `json:"chat_latency,omitempty"`
}

type UnregisterClientRequest struct {
	ClientID string `json:"client_id"`
}

type UnregisterClientResponse struct {
	Success bool `json:"success"`
}

type UpdateRegistrationRequest struct {
	ClientID string `json:"client_id"`
	Status   int    `json:"status,omitempty"`
	Metadata string `json:"metadata,omitempty"`
}

type UpdateRegistrationResponse struct {
	Registration RegistrationDTO `json:"registration"`
}

type GetRegistrationRequest struct {
	RegistrationID string `json:"registration_id"`
}

type GetRegistrationResponse struct {
	Registration RegistrationDTO `json:"registration"`
}

type ListRegistrationsRequest struct {
	Limit  int `json:"limit,omitempty"`
	Offset int `json:"offset,omitempty"`
}

type ListRegistrationsResponse struct {
	Registrations []RegistrationDTO `json:"registrations"`
	Total         int               `json:"total"`
}

type SharedRulePayload struct {
	TargetScope    int    `json:"target_scope"`
	Pattern        string `json:"pattern"`
	MatchType      int    `json:"match_type"`
	AllowedActions int    `json:"allowed_actions"`
}

type UpdateSharedRulesRequest struct {
	ExpectedRevision string              `json:"expected_revision"`
	Rules            []SharedRulePayload `json:"rules"`
}

type UpdateSharedRulesResponse struct {
	AppliedRulesCount int    `json:"applied_rules_count"`
	Revision          string `json:"revision"`
}

type ListSharedRulesResponse struct {
	Revision string              `json:"revision"`
	Rules    []SharedRulePayload `json:"rules"`
}

type CreateChatRequest struct {
	Title    string `json:"title"`
	Metadata string `json:"metadata,omitempty"`
}

type CreateChatResponse struct {
	Chat ChatDTO `json:"chat"`
}

type DeleteChatRequest struct {
	ChatID string `json:"chat_id"`
}

type DeleteChatResponse struct {
	Success bool `json:"success"`
}

type RenameChatRequest struct {
	ChatID   string `json:"chat_id"`
	NewTitle string `json:"new_title"`
}

type RenameChatResponse struct {
	Chat ChatDTO `json:"chat"`
}

type GetChatRequest struct {
	ChatID string `json:"chat_id"`
}

type GetChatResponse struct {
	Chat ChatDTO `json:"chat"`
}

type ListChatsRequest struct {
	IncludeShared bool `json:"include_shared,omitempty"`
	Limit         int  `json:"limit,omitempty"`
}

type ListChatsResponse struct {
	Chats []ChatDTO `json:"chats"`
	Total int       `json:"total"`
}

type CreateMessageRequest struct {
	ChatID       string             `json:"chat_id"`
	AuthorType   AuthorType         `json:"author_type"`
	AuthorID     string             `json:"author_id"`
	Role         MessageRole        `json:"role"`
	Content      string             `json:"content"`
	ContentType  MessageContentType `json:"content_type,omitempty"`
	TriggerAgent bool               `json:"trigger_agent,omitempty"`
	Metadata     string             `json:"metadata,omitempty"`
}

type CreateMessageResponse struct {
	CreatedMessage   MessageDTO  `json:"created_message"`
	ProcessedMessage *MessageDTO `json:"processed_message,omitempty"`
}

type UpdateMessageRequest struct {
	MessageID  string `json:"message_id"`
	NewContent string `json:"new_content"`
	Metadata   string `json:"metadata,omitempty"`
}

type UpdateMessageResponse struct {
	Message MessageDTO `json:"message"`
}

type DeleteMessageRequest struct {
	MessageID string `json:"message_id"`
}

type DeleteMessageResponse struct {
	Success bool `json:"success"`
}

type ProcessChatRequest struct {
	ChatID string `json:"chat_id"`
}

type ProcessChatResponse struct {
	ProcessedMessage MessageDTO `json:"processed_message"`
}

type GetMessagesRequest struct {
	ChatID          string `json:"chat_id"`
	SinceSequenceNo int    `json:"since_sequence_no,omitempty"`
	Limit           int    `json:"limit,omitempty"`
}

type GetMessagesResponse struct {
	ChatID   string       `json:"chat_id"`
	Messages []MessageDTO `json:"messages"`
	HasMore  bool         `json:"has_more"`
}

type RegisterToolRequest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version,omitempty"`
	SchemaJSON  string `json:"schema_json,omitempty"`
}

type RegisterToolResponse struct {
	Tool ToolDTO `json:"tool"`
}

type UnregisterToolRequest struct {
	ToolID string `json:"tool_id"`
}

type UnregisterToolResponse struct {
	Success bool `json:"success"`
}

type GetToolRequest struct {
	ToolID string `json:"tool_id"`
}

type GetToolResponse struct {
	Tool ToolDTO `json:"tool"`
}

type ListToolsRequest struct {
	RegistrationID string `json:"registration_id,omitempty"`
}

type ListToolsResponse struct {
	Tools []ToolDTO `json:"tools"`
}

type Message struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type Command struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Data   any    `json:"data,omitempty"`
}

type Response struct {
	RefID  string `json:"ref_id"`
	Status string `json:"status"`
	Data   any    `json:"data,omitempty"`
}

type Event struct {
	Topic string `json:"topic"`
	Data  any    `json:"data,omitempty"`
}

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

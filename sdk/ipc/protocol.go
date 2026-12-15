package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ProtocolVersion uint8

const ProtocolVersionCurrent ProtocolVersion = 1

type MessageType uint16

const (
	MsgRegisterClient     MessageType = 100
	MsgUnregisterClient   MessageType = 101
	MsgUpdateRegistration MessageType = 102
	MsgGetRegistration    MessageType = 103
	MsgListRegistrations  MessageType = 104
	MsgUpdateSharedRules  MessageType = 105
	MsgListSharedRules    MessageType = 106

	MsgCreateChat MessageType = 200
	MsgDeleteChat MessageType = 201
	MsgRenameChat MessageType = 202
	MsgGetChat    MessageType = 203
	MsgListChats  MessageType = 204

	MsgCreateMessage MessageType = 300
	MsgUpdateMessage MessageType = 301
	MsgDeleteMessage MessageType = 302
	MsgGetMessages   MessageType = 303

	MsgProcessChat MessageType = 350

	MsgRegisterTool   MessageType = 400
	MsgUnregisterTool MessageType = 401
	MsgGetTool        MessageType = 402
	MsgListTools      MessageType = 403

	MsgCreateVoiceSession MessageType = 500
	MsgGetVoiceSession    MessageType = 501
	MsgCloseVoiceSession  MessageType = 502

	MsgSaveMemory         MessageType = 550
	MsgSearchMemory       MessageType = 551
	MsgOpenMemory         MessageType = 552
	MsgForgetMemory       MessageType = 553
	MsgSetMemoryIndex     MessageType = 554
	MsgApproveMemory      MessageType = 555
	MsgSetMemoryInference MessageType = 556
	MsgSearchChatMemory   MessageType = 557
	MsgReadChatMemory     MessageType = 558

	MsgCreateReminder MessageType = 560
	MsgListReminders  MessageType = 561
	MsgCancelReminder MessageType = 562
)

type ErrorCode uint16

const (
	ErrSuccess          ErrorCode = 0
	ErrInvalidFormat    ErrorCode = 4000
	ErrUnauthorized     ErrorCode = 4001
	ErrForbidden        ErrorCode = 4003
	ErrNotFound         ErrorCode = 4004
	ErrConflict         ErrorCode = 4009
	ErrInternalDatabase ErrorCode = 5000
	ErrNotImplemented   ErrorCode = 5001
)

type AuthorType uint8

const (
	AuthorRegistration AuthorType = 1
	AuthorAgent        AuthorType = 2
	AuthorTool         AuthorType = 3
	AuthorSystem       AuthorType = 4
)

type MessageRole uint8

const (
	RoleUser      MessageRole = 1
	RoleAssistant MessageRole = 2
	RoleSystem    MessageRole = 3
	RoleTool      MessageRole = 4
)

type MessageContentType uint8

const (
	ContentTypeTextPlain  MessageContentType = 1
	ContentTypeMarkdown   MessageContentType = 2
	ContentTypeJSON       MessageContentType = 3
	ContentTypeToolCall   MessageContentType = 4
	ContentTypeToolResult MessageContentType = 5
)

type MessageStatus uint8

const (
	MessageSent    MessageStatus = 1
	MessageEdited  MessageStatus = 2
	MessageDeleted MessageStatus = 3
)

type ChatStatus uint8

const (
	ChatActive   ChatStatus = 1
	ChatArchived ChatStatus = 2
	ChatDeleted  ChatStatus = 3
)

type ToolStatus uint8

const (
	ToolAvailable  ToolStatus = 1
	ToolDisabled   ToolStatus = 2
	ToolDeprecated ToolStatus = 3
)

type RequestEnvelope struct {
	ProtocolVersion ProtocolVersion `json:"protocol_version"`
	RequestID       string          `json:"request_id"`
	ClientID        string          `json:"client_id"`
	Type            MessageType     `json:"type"`
	Payload         json.RawMessage `json:"payload"`
}

type ResponseEnvelope struct {
	ProtocolVersion ProtocolVersion `json:"protocol_version"`
	RequestID       string          `json:"request_id"`
	Type            MessageType     `json:"type"`
	Status          ErrorCode       `json:"status"`
	Error           *ErrorInfo      `json:"error,omitempty"`
	Payload         json.RawMessage `json:"payload,omitempty"`
}

type ErrorInfo struct {
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

var (
	ErrInvalidProtocolVersion = errors.New("ipc: unsupported protocol version")
	ErrMissingRequestID       = errors.New("ipc: request_id is required")
	ErrMissingClientID        = errors.New("ipc: client_id is required")
	ErrUnknownMessageType     = errors.New("ipc: unknown message type")
)

func MarshalPayload(payloadStruct any) (json.RawMessage, error) {
	if payloadStruct == nil {
		return json.RawMessage("{}"), nil
	}

	bytes, err := json.Marshal(payloadStruct)
	if err != nil {
		return nil, fmt.Errorf("ipc: failed to marshal payload: %w", err)
	}

	if string(bytes) == "null" {
		return json.RawMessage("{}"), nil
	}

	return json.RawMessage(bytes), nil
}

func UnmarshalPayload(raw json.RawMessage, targetStruct any) error {
	if len(raw) == 0 || string(raw) == "{}" || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, targetStruct); err != nil {
		return fmt.Errorf("ipc: failed to unmarshal payload: %w", err)
	}
	return nil
}

func NewRequestEnvelope(msgType MessageType, clientID string, payloadStruct any) (*RequestEnvelope, error) {
	cleanClientID := strings.TrimSpace(clientID)
	if cleanClientID == "" {
		return nil, ErrMissingClientID
	}

	payloadRaw, err := MarshalPayload(payloadStruct)
	if err != nil {
		return nil, err
	}

	reqID := generateUUIDv4()

	return &RequestEnvelope{
		ProtocolVersion: ProtocolVersionCurrent,
		RequestID:       reqID,
		ClientID:        cleanClientID,
		Type:            msgType,
		Payload:         payloadRaw,
	}, nil
}

func NewResponseEnvelope(requestID string, msgType MessageType, payloadStruct any) (*ResponseEnvelope, error) {
	cleanReqID := strings.TrimSpace(requestID)
	if cleanReqID == "" {
		return nil, ErrMissingRequestID
	}

	payloadRaw, err := MarshalPayload(payloadStruct)
	if err != nil {
		return nil, err
	}

	return &ResponseEnvelope{
		ProtocolVersion: ProtocolVersionCurrent,
		RequestID:       cleanReqID,
		Type:            msgType,
		Status:          ErrSuccess,
		Payload:         payloadRaw,
	}, nil
}

func NewErrorResponseEnvelope(requestID string, msgType MessageType, errCode ErrorCode, message string, details string) *ResponseEnvelope {
	return &ResponseEnvelope{
		ProtocolVersion: ProtocolVersionCurrent,
		RequestID:       strings.TrimSpace(requestID),
		Type:            msgType,
		Status:          errCode,
		Error: &ErrorInfo{
			Message: message,
			Details: details,
		},
		Payload: json.RawMessage("{}"),
	}
}

func ValidateRequestEnvelope(req *RequestEnvelope) error {
	if req == nil {
		return errors.New("ipc: nil envelope")
	}
	if req.ProtocolVersion > ProtocolVersionCurrent || req.ProtocolVersion == 0 {
		return ErrInvalidProtocolVersion
	}
	if strings.TrimSpace(req.RequestID) == "" {
		return ErrMissingRequestID
	}
	if strings.TrimSpace(req.ClientID) == "" {
		return ErrMissingClientID
	}
	if req.Type < 100 || req.Type > 599 {
		return ErrUnknownMessageType
	}
	return nil
}

func generateUUIDv4() string {
	var uuid [16]byte
	_, err := rand.Read(uuid[:])
	if err != nil {

		return fmt.Sprintf("%x-%x-%x-%x-%x", uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
	}
	uuid[6] = (uuid[6] & 0x0f) | 0x40
	uuid[8] = (uuid[8] & 0x3f) | 0x80
	buf := make([]byte, 36)
	hex.Encode(buf[0:8], uuid[0:4])
	buf[8] = '-'
	hex.Encode(buf[9:13], uuid[4:6])
	buf[13] = '-'
	hex.Encode(buf[14:18], uuid[6:8])
	buf[18] = '-'
	hex.Encode(buf[19:23], uuid[8:10])
	buf[23] = '-'
	hex.Encode(buf[24:36], uuid[10:16])
	return string(buf)
}

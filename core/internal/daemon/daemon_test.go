package daemon

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestDaemon_Bootstrap_Success(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_jay.db")

	t.Setenv("XDG_RUNTIME_DIR", tempDir)
	t.Setenv("LLM_PROVIDER", "mock")

	d, err := NewDaemon(dbPath)
	if err != nil {
		t.Fatalf("falha ao inicializar Daemon: %v", err)
	}
	defer d.Stop()

	if d.Router() == nil {
		t.Fatalf("esperava Router RPC instanciado no Daemon")
	}
}

func TestDaemon_UnknownLLMProvider(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_jay.db")

	t.Setenv("XDG_RUNTIME_DIR", tempDir)
	t.Setenv("LLM_PROVIDER", "provedor_desconhecido_invalido")

	_, err := NewDaemon(dbPath)
	if err == nil {
		t.Fatalf("esperava erro ao informar provedor LLM desconhecido, obteve nil")
	}
}

func TestDaemon_IPC_EndToEnd(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "e2e_jay.db")
	socketDir := filepath.Join(tempDir, "jay_sock")

	_ = os.MkdirAll(socketDir, 0700)
	socketPath := filepath.Join(socketDir, "jay", "jay.sock")

	t.Setenv("XDG_RUNTIME_DIR", socketDir)
	t.Setenv("LLM_PROVIDER", "mock")

	d, err := NewDaemon(dbPath)
	if err != nil {
		t.Fatalf("falha ao instanciar Daemon: %v", err)
	}

	defer d.Stop()
	if err := d.server.Start(); err != nil {
		t.Fatal(err)
	}

	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		t.Fatalf("falha ao conectar ao socket Unix %s: %v", socketPath, err)
	}
	defer conn.Close()

	encoder := json.NewEncoder(conn)
	decoder := json.NewDecoder(conn)

	regReqPayload := ipc.RegisterClientRequest{ClientID: "client_cpp_e2e"}
	regReqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgRegisterClient, "client_cpp_e2e", regReqPayload)

	if err := encoder.Encode(regReqEnv); err != nil {
		t.Fatalf("falha ao enviar envelope de registro: %v", err)
	}

	var regRespEnv ipc.ResponseEnvelope
	if err := decoder.Decode(&regRespEnv); err != nil {
		t.Fatalf("falha ao receber resposta do registro: %v", err)
	}

	if regRespEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava status 0 no registro, obteve %d", regRespEnv.Status)
	}

	chatReqPayload := ipc.CreateChatRequest{Title: "Chat E2E Integração"}
	chatReqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgCreateChat, "client_cpp_e2e", chatReqPayload)

	if err := encoder.Encode(chatReqEnv); err != nil {
		t.Fatalf("falha ao enviar envelope de criação de chat: %v", err)
	}

	var chatRespEnv ipc.ResponseEnvelope
	if err := decoder.Decode(&chatRespEnv); err != nil {
		t.Fatalf("falha ao receber resposta de criação de chat: %v", err)
	}

	if chatRespEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava status 0 na criação do chat, obteve %d", chatRespEnv.Status)
	}

	var createChatResp ipc.CreateChatResponse
	if err := ipc.UnmarshalPayload(chatRespEnv.Payload, &createChatResp); err != nil {
		t.Fatalf("falha ao desserializar payload do chat: %v", err)
	}

	if createChatResp.Chat.Title != "Chat E2E Integração" || createChatResp.Chat.OwnerRegistrationID != "client_cpp_e2e" {
		t.Errorf("dados de chat E2E incorretos: %+v", createChatResp.Chat)
	}
}

func TestDaemon_IPC_RecentHistory(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)

	histories := make(chan []llm.Message, 1)
	localProvider := &llm.MockClient{
		ResponseFn: func(history []llm.Message) (*llm.Response, error) {
			select {
			case histories <- history:
				return &llm.Response{Text: "Local reply"}, nil
			default:
				return nil, fmt.Errorf("provider received an unexpected additional request")
			}
		},
	}
	_, socketPath := startIPCDaemon(t, runtimeDir, localProvider)
	client := dialIPCTestClient(t, socketPath, "recent_history_test")
	rpc := client.call
	chatID := client.createChat("History regression")

	const historyLimit, totalMessages, deletedMessage = 100, 106, 60
	var activeMessages []string
	for i := 1; i <= totalMessages; i++ {
		content := fmt.Sprintf("message %03d", i)
		var created ipc.CreateMessageResponse
		rpc(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chatID, Content: content}, &created)
		if i == deletedMessage {
			rpc(ipc.MsgDeleteMessage, ipc.DeleteMessageRequest{MessageID: created.CreatedMessage.ID}, nil)
		} else {
			activeMessages = append(activeMessages, content)
		}
	}

	var page ipc.GetMessagesResponse
	rpc(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chatID, SinceSequenceNo: 1, Limit: 2}, &page)
	if !page.HasMore || len(page.Messages) != 2 || page.Messages[0].SequenceNo != 2 || page.Messages[1].SequenceNo != 3 {
		t.Fatalf("unexpected public cursor page: %+v", page)
	}

	var processed ipc.ProcessChatResponse
	rpc(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chatID}, &processed)
	if reply := processed.ProcessedMessage; reply.Content != "Local reply" || reply.SequenceNo != totalMessages+1 {
		t.Fatalf("unexpected assistant reply: %+v", reply)
	}

	var history []llm.Message
	select {
	case history = <-histories:
	default:
		t.Fatal("provider did not receive chat history")
	}
	if len(history) != historyLimit {
		t.Fatalf("provider received %d messages, want %d", len(history), historyLimit)
	}
	want := activeMessages[len(activeMessages)-historyLimit:]
	for i, message := range history {
		if message.Role != llm.RoleUser || len(message.Parts) != 1 || message.Parts[0].Text != want[i] {
			t.Fatalf("provider history[%d] = %+v, want one user message containing %q", i, message, want[i])
		}
	}
}

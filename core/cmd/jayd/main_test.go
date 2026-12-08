package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestJaydRestart(t *testing.T) {
	if os.Getenv("JAYD_RESTART_TEST_CHILD") == "1" {
		main()
		return
	}

	const clientID = "restart_test"
	const title = "Persistent conversation"
	const content = "Message before restart"
	dir := t.TempDir()

	first, stopFirst := startJaydProcess(t, dir, clientID)
	first(ipc.MsgRegisterClient, ipc.RegisterClientRequest{ClientID: clientID}, nil)
	var createdChat ipc.CreateChatResponse
	first(ipc.MsgCreateChat, ipc.CreateChatRequest{Title: title}, &createdChat)
	chatID := createdChat.Chat.ID

	var created ipc.CreateMessageResponse
	first(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chatID, Content: content}, &created)
	if message := created.CreatedMessage; message.Content != content || message.Role != ipc.RoleUser || message.SequenceNo != 1 {
		t.Fatalf("unexpected user message: %+v", message)
	}
	var processed ipc.ProcessChatResponse
	first(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chatID}, &processed)
	if reply := processed.ProcessedMessage; reply.Content != "Mock Response" || reply.Role != ipc.RoleAssistant || reply.SequenceNo != 2 {
		t.Fatalf("unexpected mock reply: %+v", reply)
	}
	stopFirst()

	lockPath := filepath.Join(dir, "jay", "jay.sock.lock")
	firstLock, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	second, stopSecond := startJaydProcess(t, dir, clientID)
	secondLock, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(firstLock, secondLock) {
		t.Fatal("restart did not reuse the lock file")
	}
	var chat ipc.GetChatResponse
	second(ipc.MsgGetChat, ipc.GetChatRequest{ChatID: chatID}, &chat)
	if chat.Chat.ID != chatID || chat.Chat.Title != title || chat.Chat.OwnerRegistrationID != clientID {
		t.Fatalf("unexpected chat after restart: %+v", chat.Chat)
	}
	var history ipc.GetMessagesResponse
	second(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chatID}, &history)
	want := []ipc.MessageDTO{created.CreatedMessage, processed.ProcessedMessage}
	if history.HasMore || !slices.Equal(history.Messages, want) {
		t.Fatalf("history after restart = %+v, want %+v", history, want)
	}
	stopSecond()
	t.Log("restarted jayd with the same socket lock and recovered the chat and both messages by IPC")
}

func startJaydProcess(t *testing.T, dir string, clientID string) (call func(ipc.MessageType, any, any), stop func()) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logFile, err := os.CreateTemp(dir, "jayd-*.log")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logFile.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestJaydRestart$")
	cmd.Dir = dir
	cmd.Env = []string{
		"JAYD_RESTART_TEST_CHILD=1",
		"HOME=" + dir,
		"XDG_RUNTIME_DIR=" + dir,
		"JAY_DB_PATH=" + filepath.Join(dir, "jay.db"),
		"LLM_PROVIDER=mock",
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	t.Cleanup(func() {
		cancel()
		if !waited {
			_ = cmd.Wait()
		}
	})

	socketPath := filepath.Join(dir, "jay", "jay.sock")
	var conn net.Conn
	for {
		conn, err = (&net.Dialer{Timeout: 100 * time.Millisecond}).DialContext(ctx, "unix", socketPath)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			output, _ := os.ReadFile(logFile.Name())
			t.Fatalf("waiting for jayd socket: %v\n%s", err, output)
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	encoder, decoder := json.NewEncoder(conn), json.NewDecoder(conn)
	call = func(kind ipc.MessageType, payload, result any) {
		t.Helper()
		req, err := ipc.NewRequestEnvelope(kind, clientID, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := encoder.Encode(req); err != nil {
			t.Fatal(err)
		}
		var resp ipc.ResponseEnvelope
		if err := decoder.Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if resp.RequestID != req.RequestID || resp.Type != kind || resp.Status != ipc.ErrSuccess {
			t.Fatalf("RPC %d returned %+v", kind, resp)
		}
		if result != nil {
			if err := ipc.UnmarshalPayload(resp.Payload, result); err != nil {
				t.Fatal(err)
			}
		}
	}
	stop = func() {
		t.Helper()
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		err := cmd.Wait()
		waited = true
		if err != nil {
			output, _ := os.ReadFile(logFile.Name())
			t.Fatalf("jayd exited with %v\n%s", err, output)
		}
		if _, err := os.Lstat(socketPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected jayd to remove its socket on shutdown, got %v", err)
		}
	}
	return call, stop
}

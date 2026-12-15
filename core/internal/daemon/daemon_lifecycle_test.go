package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestDaemon_IPCPipelinedRequests(t *testing.T) {
	_, socketPath := startIPCDaemon(t, t.TempDir(), llm.NewMockClient())
	client := dialIPCTestClient(t, socketPath, "pipeline_test")
	registerID := client.send(ipc.MsgRegisterClient, ipc.RegisterClientRequest{ClientID: client.id})
	createID := client.send(ipc.MsgCreateChat, ipc.CreateChatRequest{Title: "Pipelined chat"})

	client.receive(ipc.MsgRegisterClient, registerID, nil)
	var created ipc.CreateChatResponse
	client.receive(ipc.MsgCreateChat, createID, &created)
	if created.Chat.OwnerRegistrationID != client.id {
		t.Fatalf("unexpected chat owner: %q", created.Chat.OwnerRegistrationID)
	}
}

func TestDaemon_DisconnectCancelsGeneration(t *testing.T) {
	entered := make(chan struct{}, 1)
	canceled := make(chan error, 1)
	provider := providerFunc(func(ctx context.Context) (*llm.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		canceled <- ctx.Err()
		return nil, ctx.Err()
	})
	_, socketPath := startIPCDaemon(t, t.TempDir(), provider)
	client := dialIPCTestClient(t, socketPath, "disconnect_test")
	chatID := client.createChat("Disconnect test")
	client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chatID, Content: "Original message"}, nil)

	client.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chatID})
	await(t, entered)
	if err := client.conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := await(t, canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("provider returned %v, want context.Canceled", err)
	}

	reconnected := dialIPCTestClient(t, socketPath, client.id)
	var page ipc.GetMessagesResponse
	reconnected.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chatID}, &page)
	if len(page.Messages) != 1 || page.Messages[0].Content != "Original message" {
		t.Fatalf("unexpected messages after reconnect: %+v", page.Messages)
	}
}

func TestDaemon_ShutdownDeadline(t *testing.T) {
	entered := make(chan struct{}, 1)
	canceled := make(chan error, 1)
	release := make(chan struct{})
	provider := providerFunc(func(ctx context.Context) (*llm.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		canceled <- ctx.Err()
		<-release
		return nil, ctx.Err()
	})
	d, socketPath := startIPCDaemon(t, t.TempDir(), provider)
	finish := sync.OnceFunc(func() { close(release) })
	t.Cleanup(finish)
	db := d.engine.DB()

	client := dialIPCTestClient(t, socketPath, "shutdown_test")
	chatID := client.createChat("Shutdown test")
	client.send(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chatID})
	await(t, entered)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := d.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown while handler is draining = %v, want deadline error", err)
	}
	if err := await(t, canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("provider returned %v, want context.Canceled", err)
	}
	if conn, err := net.DialTimeout("unix", socketPath, time.Second); err == nil {
		conn.Close()
		t.Fatal("listener accepted a connection during shutdown")
	}
	var resp ipc.ResponseEnvelope
	if err := client.decoder.Decode(&resp); err == nil {
		t.Fatal("connection stayed open during shutdown")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatalf("connection remained open until its I/O deadline: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("storage closed while handler was active: %v", err)
	}

	finish()
	if err := d.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := db.Ping(); err == nil {
		t.Fatal("storage remained open after shutdown completed")
	}
}

type providerFunc func(context.Context) (*llm.Response, error)

func (f providerFunc) GenerateContent(ctx context.Context, _ []llm.Message, _ []tools.Definition) (*llm.Response, error) {
	return f(ctx)
}

func startIPCDaemon(t *testing.T, runtimeDir string, provider llm.Client) (*Daemon, string) {
	t.Helper()
	return startIPCDaemonWithClock(t, runtimeDir, provider, time.Now)
}

func startIPCDaemonWithClock(t *testing.T, runtimeDir string, provider llm.Client, now func() time.Time) (*Daemon, string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	d, err := newDaemonWithClock(filepath.Join(runtimeDir, "jay.db"), func() (llm.Client, error) { return provider, nil }, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Stop(); err != nil {
			t.Error(err)
		}
	})
	if err := d.server.Start(); err != nil {
		t.Fatal(err)
	}
	return d, filepath.Join(runtimeDir, "jay", "jay.sock")
}

type ipcTestClient struct {
	t       *testing.T
	id      string
	conn    net.Conn
	encoder *json.Encoder
	decoder *json.Decoder
}

func dialIPCTestClient(t *testing.T, path, id string) *ipcTestClient {
	t.Helper()
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return &ipcTestClient{t: t, id: id, conn: conn, encoder: json.NewEncoder(conn), decoder: json.NewDecoder(conn)}
}

func (c *ipcTestClient) send(kind ipc.MessageType, payload any) string {
	c.t.Helper()
	req, err := ipc.NewRequestEnvelope(kind, c.id, payload)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.encoder.Encode(req); err != nil {
		c.t.Fatal(err)
	}
	return req.RequestID
}

func (c *ipcTestClient) call(kind ipc.MessageType, payload, result any) {
	c.t.Helper()
	id := c.send(kind, payload)
	c.receive(kind, id, result)
}

func (c *ipcTestClient) receive(kind ipc.MessageType, id string, result any) {
	c.t.Helper()
	var resp ipc.ResponseEnvelope
	if err := c.decoder.Decode(&resp); err != nil {
		c.t.Fatal(err)
	}
	if resp.RequestID != id || resp.Type != kind || resp.Status != ipc.ErrSuccess {
		c.t.Fatalf("RPC %d failed: %+v", kind, resp)
	}
	if result != nil {
		if err := ipc.UnmarshalPayload(resp.Payload, result); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *ipcTestClient) createChat(title string) string {
	c.t.Helper()
	c.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{ClientID: c.id}, nil)
	var created ipc.CreateChatResponse
	c.call(ipc.MsgCreateChat, ipc.CreateChatRequest{Title: title}, &created)
	return created.Chat.ID
}

func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for lifecycle event")
		var zero T
		return zero
	}
}

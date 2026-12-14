package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"sync"

	"github.com/GkIgor/jay-ia/core/internal/latency"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type IPCEvent struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload,omitempty"`
}

type Server struct {
	socketPath string
	lock       *os.File
	handler    func(ipc.Message) ipc.Message
	rawHandler func(ctx context.Context, rawRequest []byte) []byte

	mu       sync.Mutex
	listener net.Listener
	closing  bool
	clients  map[*ipcClient]struct{}
	workers  sync.WaitGroup
	stopOnce sync.Once
	stopErr  error
}

type ipcClient struct {
	conn   net.Conn
	cancel context.CancelFunc
	outbox chan any
}

const clientQueueSize = 100

func NewServer(handler func(ipc.Message) ipc.Message) (*Server, error) {
	return newServerInternal(handler, nil)
}

func NewRawServer(rawHandler func(ctx context.Context, rawRequest []byte) []byte) (*Server, error) {
	return newServerInternal(nil, rawHandler)
}

func newServerInternal(handler func(ipc.Message) ipc.Message, rawHandler func(ctx context.Context, rawRequest []byte) []byte) (*Server, error) {
	socketPath := getSocketPath()
	lock, err := reserveSocket(socketPath)
	if err != nil {
		return nil, err
	}

	return &Server{
		socketPath: socketPath,
		lock:       lock,
		handler:    handler,
		rawHandler: rawHandler,
		clients:    make(map[*ipcClient]struct{}),
	}, nil
}

func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closing {
		return net.ErrClosed
	}
	if s.listener != nil {
		return fmt.Errorf("IPC server is already started")
	}

	listener, err := net.Listen("unix", s.socketPath)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.socketPath, err)
	}
	s.listener = listener
	log.Printf("IPC server listening on %s", s.socketPath)

	s.workers.Go(func() { s.acceptLoop(listener) })
	return nil
}

func (s *Server) acceptLoop(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("IPC accept failed: %v", err)
			}
			return
		}

		s.mu.Lock()
		if s.closing {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		client := &ipcClient{conn: conn, cancel: cancel, outbox: make(chan any, clientQueueSize)}
		s.clients[client] = struct{}{}
		s.workers.Go(func() { s.handleConnection(ctx, client) })
		s.mu.Unlock()
	}
}

func (s *Server) handleConnection(ctx context.Context, client *ipcClient) {
	pending := make(chan json.RawMessage, clientQueueSize)
	var workers sync.WaitGroup
	defer func() {
		client.cancel()
		_ = client.conn.Close()
		workers.Wait()

		s.mu.Lock()
		delete(s.clients, client)
		s.mu.Unlock()
	}()

	workers.Go(func() { client.writeReplies(ctx) })
	workers.Go(func() { s.processRequests(latency.WithConnection(ctx), client, pending) })

	decoder := json.NewDecoder(client.conn)
	for {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil || ctx.Err() != nil {
			return
		}

		select {
		case pending <- raw:
		default:
			log.Printf("IPC request queue full, closing client connection")
			return
		}
	}
}

func (client *ipcClient) writeReplies(ctx context.Context) {
	encoder := json.NewEncoder(client.conn)
	for {
		select {
		case <-ctx.Done():
			return
		case reply := <-client.outbox:
			if err := encoder.Encode(reply); err != nil {
				client.cancel()
				_ = client.conn.Close()
				return
			}
		}
	}
}

func (s *Server) processRequests(ctx context.Context, client *ipcClient, pending <-chan json.RawMessage) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("IPC request handler panicked: %v", recovered)
			client.cancel()
			_ = client.conn.Close()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case raw := <-pending:
			if ctx.Err() != nil {
				return
			}

			reply := s.dispatch(ctx, raw)
			if reply == nil {
				continue
			}

			select {
			case <-ctx.Done():
				return
			case client.outbox <- reply:
			}
		}
	}
}

func (s *Server) dispatch(ctx context.Context, raw json.RawMessage) any {
	if s.rawHandler != nil {
		return json.RawMessage(s.rawHandler(ctx, raw))
	}

	var msg ipc.Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil
	}

	if s.handler != nil {
		return s.handler(msg)
	}
	return ipc.Message{
		Type: "response",
		Payload: ipc.Response{
			Status: "error",
			Data:   "No message handler configured",
		},
	}
}

func (s *Server) Broadcast(event IPCEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return
	}

	for client := range s.clients {
		select {
		case client.outbox <- event:
		default:
			log.Printf("IPC write queue full, dropping broadcast event")
		}
	}
}

func (s *Server) Close() error {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.closing = true
		if s.listener != nil {
			s.stopErr = s.listener.Close()
		}
		for client := range s.clients {
			client.cancel()
			_ = client.conn.Close()
		}
		s.mu.Unlock()

		s.workers.Wait()
		// Keep the lock file on disk so each instance locks the same inode.
		s.stopErr = errors.Join(s.stopErr, s.lock.Close())
	})
	return s.stopErr
}

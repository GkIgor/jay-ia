package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSocketReservation(t *testing.T) {
	t.Run("running instance and restart", func(t *testing.T) {
		t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
		first := startTestServer(t, echoRequest)

		if _, err := NewRawServer(echoRequest); !errors.Is(err, ErrSocketInUse) {
			t.Fatalf("second instance returned %v, want ErrSocketInUse", err)
		}
		assertEcho(t, dialTestServer(t, first.socketPath), "first")
		if err := first.Close(); err != nil {
			t.Fatal(err)
		}
		second := startTestServer(t, echoRequest)
		assertEcho(t, dialTestServer(t, second.socketPath), "second")
	})

	t.Run("legacy listener", func(t *testing.T) {
		runtimeDir := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
		path := makeTestSocketPath(t, runtimeDir)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()

		if _, err := NewRawServer(echoRequest); !errors.Is(err, ErrSocketInUse) {
			t.Fatalf("startup returned %v, want ErrSocketInUse", err)
		}
		dialTestServer(t, path)
	})

	t.Run("orphan", func(t *testing.T) {
		runtimeDir := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
		path := makeTestSocketPath(t, runtimeDir)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		listener.SetUnlinkOnClose(false)
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		server := startTestServer(t, echoRequest)
		assertEcho(t, dialTestServer(t, server.socketPath), "after orphan")
	})

	t.Run("regular file", func(t *testing.T) {
		runtimeDir := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
		path := makeTestSocketPath(t, runtimeDir)
		if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewRawServer(echoRequest); err == nil {
			t.Fatal("startup succeeded over a regular file")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
			t.Fatalf("regular file changed: %q, %v", data, err)
		}
	})
}

func TestIPCRequestOrder(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	entered := make(chan string, 2)
	release := make(chan struct{})
	server := startTestServer(t, func(ctx context.Context, raw []byte) []byte {
		entered <- string(raw)
		if string(raw) == `"first"` {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return raw
	})
	conn := dialTestServer(t, server.socketPath)
	if _, err := conn.Write([]byte("\"first\"\n\"second\"\n")); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-entered:
		if got != `"first"` {
			t.Fatalf("first handler saw %s", got)
		}
	case <-time.After(time.Second):
		t.Fatal("first handler did not start")
	}
	select {
	case got := <-entered:
		t.Fatalf("handler for %s started before the first completed", got)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)

	decoder := json.NewDecoder(conn)
	for _, want := range []string{"first", "second"} {
		var got string
		if err := decoder.Decode(&got); err != nil || got != want {
			t.Fatalf("reply = %q, %v, want %q", got, err, want)
		}
	}
}

func TestIPCHalfCloseEndsSession(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	entered := make(chan struct{})
	canceled := make(chan error, 1)
	server := startTestServer(t, func(ctx context.Context, raw []byte) []byte {
		close(entered)
		<-ctx.Done()
		canceled <- ctx.Err()
		return raw
	})
	conn := dialTestServer(t, server.socketPath)
	if err := json.NewEncoder(conn).Encode("start"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handler returned %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("write half-close did not cancel the session")
	}
}

func TestIPCRequestQueueLimit(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	entered := make(chan struct{})
	canceled := make(chan error, 1)
	server := startTestServer(t, func(ctx context.Context, raw []byte) []byte {
		close(entered)
		<-ctx.Done()
		canceled <- ctx.Err()
		return raw
	})
	conn := dialTestServer(t, server.socketPath)
	encoder := json.NewEncoder(conn)
	if err := encoder.Encode("active"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	for i := 0; i <= clientQueueSize; i++ {
		if err := encoder.Encode(i); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handler returned %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queue overflow did not cancel the session")
	}
}

func startTestServer(t *testing.T, handler func(context.Context, []byte) []byte) *Server {
	t.Helper()
	server, err := NewRawServer(handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	return server
}

func dialTestServer(t *testing.T, path string) *net.UnixConn {
	t.Helper()
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return conn
}

func makeTestSocketPath(t *testing.T, runtimeDir string) string {
	t.Helper()
	dir := filepath.Join(runtimeDir, "jay")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "jay.sock")
}

func echoRequest(_ context.Context, raw []byte) []byte {
	return raw
}

func assertEcho(t *testing.T, conn net.Conn, want string) {
	t.Helper()
	if err := json.NewEncoder(conn).Encode(want); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := json.NewDecoder(conn).Decode(&got); err != nil || got != want {
		t.Fatalf("echo = %q, %v, want %q", got, err, want)
	}
}

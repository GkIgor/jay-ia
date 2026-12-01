package commands

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func getSocketPath() string {
	xdgRuntimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if xdgRuntimeDir != "" {
		return filepath.Join(xdgRuntimeDir, "jay", "jay.sock")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/jay/jay.sock"
	}
	return filepath.Join(home, ".jay", "jay.sock")
}

func sendRPC(msgType ipc.MessageType, clientID string, payload any) (*ipc.ResponseEnvelope, error) {
	socketPath := getSocketPath()

	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to daemon at %s: %w (make sure 'jayd' is running)", socketPath, err)
	}
	defer conn.Close()

	if clientID == "" {
		clientID = "cli_user"
	}

	reqEnv, err := ipc.NewRequestEnvelope(msgType, clientID, payload)
	if err != nil {
		return nil, fmt.Errorf("failed to build request envelope: %w", err)
	}

	encoder := json.NewEncoder(conn)
	decoder := json.NewDecoder(conn)

	if err := encoder.Encode(reqEnv); err != nil {
		return nil, fmt.Errorf("failed to send request on socket: %w", err)
	}

	var respEnv ipc.ResponseEnvelope
	if err := decoder.Decode(&respEnv); err != nil {
		return nil, fmt.Errorf("failed to read response from socket: %w", err)
	}

	return &respEnv, nil
}

func getErrorMessage(resp *ipc.ResponseEnvelope) string {
	if resp.Error != nil && resp.Error.Message != "" {
		return resp.Error.Message
	}
	return fmt.Sprintf("error code %d", resp.Status)
}

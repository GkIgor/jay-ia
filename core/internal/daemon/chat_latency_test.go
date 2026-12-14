package daemon

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const latencyToken = "b89ff090788443b48ad9a5c5db19c932"

func TestChatLatencyOverSocket(t *testing.T) {
	dir := t.TempDir()
	var reject atomic.Bool
	provider := providerFunc(func(ctx context.Context) (*llm.Response, error) {
		select {
		case <-time.After(15 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if reject.Load() {
			return nil, errors.New("private provider error")
		}
		return &llm.Response{Text: "private mock reply"}, nil
	})
	d, socket := startIPCDaemon(t, dir, provider)
	client := dialIPCTestClient(t, socket, "test-latency-owner")
	var reg ipc.RegisterClientResponse
	client.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{}, &reg)
	if !reg.ChatLatency {
		t.Fatal("missing registration capability")
	}
	chat := client.createChat("private title")
	tag := ipc.ChatLatencyTag{Token: latencyToken}
	latencyCall(t, client, ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "private input"}, tag, ipc.ErrSuccess)
	latencyCall(t, client, ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, tag, ipc.ErrSuccess)

	total, save, generation, frame := 28, 2, 18, 7
	report := ipc.ChatLatencyReport{Token: tag.Token, Outcome: "visible", ElapsedMS: &total, SaveRPCMS: &save, GenerationRPCMS: &generation, UIFrameMS: &frame}
	other := dialIPCTestClient(t, socket, client.id)
	latencyCall(t, other, ipc.MsgReportChatLatency, report, nil, ipc.ErrForbidden)
	other.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{}, nil)
	latencyCall(t, other, ipc.MsgReportChatLatency, report, nil, ipc.ErrNotFound)
	latencyCall(t, client, ipc.MsgReportChatLatency, map[string]any{"token": tag.Token, "outcome": "visible", "answer": "private answer"}, nil, ipc.ErrInvalidFormat)
	latencyCall(t, client, ipc.MsgReportChatLatency, map[string]any{"token": tag.Token, "outcome": "visible", "elapsed_ms": -1}, nil, ipc.ErrInvalidFormat)
	report.ElapsedMS = &save
	latencyCall(t, client, ipc.MsgReportChatLatency, report, nil, ipc.ErrInvalidFormat)
	report.ElapsedMS = &total
	latencyCall(t, client, ipc.MsgReportChatLatency, report, nil, ipc.ErrSuccess)
	latencyCall(t, client, ipc.MsgReportChatLatency, report, nil, ipc.ErrConflict)

	reject.Store(true)
	retry := ipc.ChatLatencyTag{Token: "9d86c1cce17c43629986101a83bf3b35", Retry: true}
	latencyCall(t, client, ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, retry, ipc.ErrInternalDatabase)
	latencyCall(t, client, ipc.MsgReportChatLatency, ipc.ChatLatencyReport{Token: retry.Token, Outcome: "generation_failed", ElapsedMS: &total}, nil, ipc.ErrSuccess)
	if err := d.Stop(); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("sqlite", filepath.Join(dir, "logs", "chat-latency.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM chat_latency
WHERE kind='send' AND generation_status='ok' AND save_status='ok'
  AND save_us >= 0 AND generation_us >= 15000 AND reply_persist_us >= 0
  AND qt_outcome='visible' AND qt_total_ms=28 AND qt_ui_frame_ms=7`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("visible correlated row count=%d err=%v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM chat_latency
WHERE kind='retry' AND generation_status='failed' AND generation_us >= 15000
  AND save_us IS NULL AND reply_persist_us IS NULL AND qt_total_ms IS NULL
  AND qt_outcome='generation_failed'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed retry row count=%d err=%v", count, err)
	}
}

func TestChatLatencyUnavailableDoesNotBlockSocket(t *testing.T) {
	for _, scenario := range []string{"unsafe file", "exclusive lock"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			logDir := filepath.Join(dir, "logs")
			path := filepath.Join(logDir, "chat-latency.sqlite3")
			if scenario == "unsafe file" {
				if err := os.Mkdir(logDir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("do not overwrite"), 0644); err != nil {
					t.Fatal(err)
				}
			}

			d, socket := startIPCDaemon(t, dir, llm.NewMockClient())
			client := dialIPCTestClient(t, socket, "latency-lock-check")
			client.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{}, nil)
			chat := client.createChat("latency check")
			client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "seed"}, nil)

			if scenario == "exclusive lock" {
				db, err := sql.Open("sqlite", "file:"+path+"?mode=rw")
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				db.SetMaxOpenConns(1)
				seedChat := client.createChat("journal warm-up")
				until := time.Now().Add(3 * time.Second)
				for {
					client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: seedChat, Content: "warm-up"}, nil)
					time.Sleep(100 * time.Millisecond)
					var count int
					err := db.QueryRow("SELECT count(*) FROM chat_latency").Scan(&count)
					if err == nil && count > 0 {
						break
					}
					if time.Now().After(until) {
						t.Fatalf("initial log row unavailable: %v", err)
					}
				}
				if _, err := db.Exec("PRAGMA busy_timeout=1000; BEGIN EXCLUSIVE"); err != nil {
					t.Fatal(err)
				}
				defer db.Exec("ROLLBACK")
			}

			started := time.Now()
			client.call(ipc.MsgCreateMessage, ipc.CreateMessageRequest{ChatID: chat, Content: "still saved"}, nil)
			client.call(ipc.MsgProcessChat, ipc.ProcessChatRequest{ChatID: chat}, nil)
			var messages ipc.GetMessagesResponse
			client.call(ipc.MsgGetMessages, ipc.GetMessagesRequest{ChatID: chat}, &messages)
			if len(messages.Messages) != 3 || time.Since(started) > time.Second {
				t.Fatalf("chat failed or waited on the log: %d messages in %s", len(messages.Messages), time.Since(started))
			}
			if err := d.Stop(); err != nil {
				t.Fatal(err)
			}

			if scenario == "unsafe file" {
				content, err := os.ReadFile(path)
				if err != nil || string(content) != "do not overwrite" {
					t.Fatalf("journal replaced unsafe file: %v", err)
				}
			}
		})
	}
}

func latencyCall(t *testing.T, client *ipcTestClient, kind ipc.MessageType, payload, tag any, expected ipc.ErrorCode) {
	t.Helper()
	req, err := ipc.NewRequestEnvelope(kind, client.id, payload)
	if err != nil {
		t.Fatal(err)
	}
	if tag != nil {
		req.ChatLatency, err = ipc.MarshalPayload(tag)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := client.encoder.Encode(req); err != nil {
		t.Fatal(err)
	}
	var result ipc.ResponseEnvelope
	if err := client.decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.RequestID != req.RequestID || result.Type != kind || result.Status != expected {
		t.Fatalf("RPC %d status=%d, want %d", kind, result.Status, expected)
	}
}

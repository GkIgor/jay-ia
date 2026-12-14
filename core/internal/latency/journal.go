package latency

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

const (
	rowLimit   = 2048
	queueLimit = 64
	writeLimit = 100 * time.Millisecond
	drainLimit = 250 * time.Millisecond
)

type Journal struct {
	path  string
	queue chan record
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

func NewJournal(chatDB string) *Journal {
	if chatDB == ":memory:" || strings.HasPrefix(chatDB, "file:") {
		return nil
	}
	path, err := filepath.Abs(filepath.Join(filepath.Dir(chatDB), "logs", "chat-latency.sqlite3"))
	if err != nil {
		return nil
	}
	j := &Journal{
		path: path, queue: make(chan record, queueLimit),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	go j.run()
	return j
}

func (j *Journal) enqueue(row record) {
	select {
	case <-j.stop:
		return
	default:
	}
	select {
	case j.queue <- row:
	default:
	}
}

func (j *Journal) Close() {
	if j == nil {
		return
	}
	j.once.Do(func() { close(j.stop) })

	timer := time.NewTimer(writeLimit + drainLimit)
	defer timer.Stop()
	select {
	case <-j.done:
	case <-timer.C:
	}
}

func (j *Journal) run() {
	defer close(j.done)
	var db *sql.DB
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()

	write := func(parent context.Context, row record) {
		ctx, cancel := context.WithTimeout(parent, writeLimit)
		defer cancel()

		if db == nil {
			db = openJournal(ctx, j.path)
		}
		if db != nil {
			writeRow(ctx, db, row)
		}
	}

	for {
		select {
		case <-j.stop:
			ctx, cancel := context.WithTimeout(context.Background(), drainLimit)
			defer cancel()
			for ctx.Err() == nil {
				select {
				case row := <-j.queue:
					write(ctx, row)
				default:
					return
				}
			}
			return
		case row := <-j.queue:
			write(context.Background(), row)
		}
	}
}

func openJournal(ctx context.Context, path string) *sql.DB {
	if err := ensurePrivate(path); err != nil {
		return nil
	}

	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_pragma=busy_timeout(0)&_pragma=trusted_schema(OFF)"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil
	}
	db.SetMaxOpenConns(1)

	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil
	}
	return db
}

func ensurePrivate(path string) error {
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !owned(info, 0700) {
		return errors.New("latency log directory is not private")
	}
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0600)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || !owned(info, 0600) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("latency log file is not private")
	}
	return nil
}

func owned(info os.FileInfo, permissions os.FileMode) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && info.Mode().Perm() == permissions
}

const schema = `
PRAGMA journal_mode=DELETE;
PRAGMA max_page_count=512;
CREATE TABLE IF NOT EXISTS chat_latency (
  id INTEGER PRIMARY KEY,
  record_key BLOB NOT NULL UNIQUE,
  updated_at INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('save','process','send','retry')),
  save_status TEXT,
  generation_status TEXT,
  save_us INTEGER,
  generation_us INTEGER,
  reply_persist_us INTEGER,
  qt_outcome TEXT,
  qt_elapsed_ms INTEGER,
  qt_total_ms INTEGER,
  qt_save_rpc_ms INTEGER,
  qt_generation_rpc_ms INTEGER,
  qt_ui_frame_ms INTEGER
);`

func writeRow(ctx context.Context, db *sql.DB, row record) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()

	var outcome any
	var elapsed, total, save, generation, frame *int
	if r := row.report; r != nil {
		outcome, elapsed = r.Outcome, r.ElapsedMS
		if r.Outcome == "visible" {
			total, save, generation, frame = elapsed, r.SaveRPCMS, r.GenerationRPCMS, r.UIFrameMS
		}
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO chat_latency (
  record_key,updated_at,kind,save_status,generation_status,save_us,generation_us,
  reply_persist_us,qt_outcome,qt_elapsed_ms,qt_total_ms,qt_save_rpc_ms,
  qt_generation_rpc_ms,qt_ui_frame_ms
) VALUES (?, ?, ?, NULLIF(?,''), NULLIF(?,''), ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(record_key) DO UPDATE SET
  updated_at=excluded.updated_at, save_status=excluded.save_status,
  generation_status=excluded.generation_status, save_us=excluded.save_us,
  generation_us=excluded.generation_us, reply_persist_us=excluded.reply_persist_us,
  qt_outcome=excluded.qt_outcome, qt_elapsed_ms=excluded.qt_elapsed_ms,
  qt_total_ms=excluded.qt_total_ms, qt_save_rpc_ms=excluded.qt_save_rpc_ms,
  qt_generation_rpc_ms=excluded.qt_generation_rpc_ms, qt_ui_frame_ms=excluded.qt_ui_frame_ms`,
		row.key[:], time.Now().Unix(), row.kind, row.saveStatus, row.generateStatus,
		row.durations[Save], row.durations[Generation], row.durations[ReplyPersistence],
		outcome, elapsed, total, save, generation, frame)
	if err != nil {
		return
	}

	_, err = tx.ExecContext(ctx, `DELETE FROM chat_latency WHERE id <= (
SELECT id FROM chat_latency ORDER BY id DESC LIMIT 1 OFFSET ?)`, rowLimit)
	if err == nil {
		_ = tx.Commit()
	}
}

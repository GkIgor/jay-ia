package latency

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"testing"
)

func TestJournalRetainsBoundedRows(t *testing.T) {
	ctx := context.Background()
	db := openJournal(ctx, filepath.Join(t.TempDir(), "logs", "chat-latency.sqlite3"))
	if db == nil {
		t.Fatal("failed to open private journal")
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA synchronous=OFF"); err != nil {
		t.Fatal(err)
	}
	for i := range rowLimit + 3 {
		row := record{kind: "save"}
		binary.LittleEndian.PutUint64(row.key[:], uint64(i))
		writeRow(ctx, db, row)
	}

	var count, first int
	if err := db.QueryRow("SELECT count(*), min(id) FROM chat_latency").Scan(&count, &first); err != nil || count != rowLimit || first != 4 {
		t.Fatalf("row cap failed: count=%d first=%d err=%v", count, first, err)
	}
}

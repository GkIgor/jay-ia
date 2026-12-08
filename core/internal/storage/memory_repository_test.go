package storage

import (
	"errors"
	"fmt"
	"testing"
)

func TestMemoryRepository_IndexIsBoundedAndIdempotent(t *testing.T) {
	db := newTestEngine(t).DB()
	migrator, err := NewMigrationEngine(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrator.Run(); err != nil {
		t.Fatal(err)
	}
	const count = maxAutomaticEpisodes + 1
	if _, err := db.Exec(`
		INSERT INTO registrations(id) VALUES ('owner'), ('other');
		INSERT INTO chats(id, owner_registration_id, title) VALUES ('chat', 'owner', 'Fixture');
		WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < ?)
		INSERT INTO messages(id, chat_id, author_id, role, content, sequence_no)
		SELECT printf('message-%d', n), 'chat', 'owner', 1, 'Synthetic note', n FROM seq;
	`, count); err != nil {
		t.Fatal(err)
	}
	repo, err := NewMemoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := repo.SetAutoIndex(ctx, "owner", true); err != nil {
		t.Fatal(err)
	}
	if err := repo.IndexMessage(ctx, "other", "wrong-owner", "message-1"); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= count; n++ {
		if err := repo.IndexMessage(ctx, "owner", fmt.Sprintf("episode-%d", n), fmt.Sprintf("message-%d", n)); err != nil {
			t.Fatal(err)
		}
	}
	episodes, err := repo.Search(ctx, "owner", MemoryQuery{Limit: count})
	if err != nil || len(episodes) != maxAutomaticEpisodes {
		t.Fatalf("expected at most %d candidates, got %d, error %v", maxAutomaticEpisodes, len(episodes), err)
	}
	if err := repo.Forget(ctx, "owner", "episode-1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.IndexMessage(ctx, "owner", "replayed", "message-1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.Open(ctx, "owner", "replayed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("forgotten candidate was recreated: %v", err)
	}
	if err := repo.IndexMessage(ctx, "owner", "duplicate", "message-2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.Open(ctx, "owner", "duplicate"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("duplicate candidate was created: %v", err)
	}

	if _, err := db.Exec(`UPDATE registrations SET status = 2 WHERE id = 'owner';`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE registrations SET status = 1 WHERE id = 'owner';`); err != nil {
		t.Fatal(err)
	}
	if results, err := repo.Search(ctx, "owner", MemoryQuery{Limit: count}); err != nil || len(results) != 0 {
		t.Fatalf("revoked automatic episodes became visible after reactivation: %d, %v", len(results), err)
	}
}

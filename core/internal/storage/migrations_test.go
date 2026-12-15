package storage

import (
	"errors"
	"testing"
)

func newTestEngine(t *testing.T) *StorageEngine {
	t.Helper()
	engine, err := NewStorageEngine(Config{DatabasePath: ":memory:"})
	if err != nil {
		t.Fatalf("falha no NewStorageEngine: %v", err)
	}
	if err := engine.Open(); err != nil {
		t.Fatalf("falha no Open(): %v", err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	return engine
}

func TestMigrationEngine_NilDatabase(t *testing.T) {
	_, err := NewMigrationEngine(nil)
	if !errors.Is(err, ErrNilDatabase) {
		t.Fatalf("esperava ErrNilDatabase, obteve: %v", err)
	}
}

func TestMigrationEngine_Run(t *testing.T) {
	engine := newTestEngine(t)

	migrator, err := NewMigrationEngine(engine.DB())
	if err != nil {
		t.Fatalf("falha no NewMigrationEngine: %v", err)
	}

	if err := migrator.Run(); err != nil {
		t.Fatalf("falha no Run(): %v", err)
	}

	version, err := migrator.CurrentVersion()
	if err != nil {
		t.Fatalf("falha ao consultar CurrentVersion: %v", err)
	}
	if version != 4 {
		t.Fatalf("expected schema version 4, got %d", version)
	}

	expectedTables := []string{
		"registrations", "shared_rules", "chats", "messages", "tools", "voice_sessions", "memory_episodes", "memory_index_opt_in", "reminders",
	}
	db := engine.DB()
	for _, table := range expectedTables {
		var name string
		err := db.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='table' AND name=?;", table,
		).Scan(&name)
		if err != nil {
			t.Errorf("tabela %q não encontrada após migration v1: %v", table, err)
		}
	}

	expectedIndexes := []string{
		"idx_shared_rules_reg", "idx_chats_owner", "idx_messages_chat_seq",
		"idx_tools_reg", "idx_voice_sessions_chat", "reminders_owner_schedule", "reminders_open_identity",
	}
	for _, idx := range expectedIndexes {
		var name string
		err := db.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='index' AND name=?;", idx,
		).Scan(&name)
		if err != nil {
			t.Errorf("índice %q não encontrado após migration v1: %v", idx, err)
		}
	}
}

func TestMigrationEngine_Idempotency(t *testing.T) {
	engine := newTestEngine(t)

	migrator, err := NewMigrationEngine(engine.DB())
	if err != nil {
		t.Fatalf("falha no NewMigrationEngine: %v", err)
	}

	if err := migrator.Run(); err != nil {
		t.Fatalf("falha na primeira execução do Run(): %v", err)
	}

	if err := migrator.Run(); err != nil {
		t.Fatalf("segunda execução do Run() retornou erro inesperado: %v", err)
	}

	version, err := migrator.CurrentVersion()
	if err != nil {
		t.Fatalf("falha ao consultar CurrentVersion: %v", err)
	}
	if version != 4 {
		t.Fatalf("expected schema version 4, got %d", version)
	}
}

func TestMigrationEngine_UpgradeV1WithoutBackfill(t *testing.T) {
	db := newTestEngine(t).DB()
	migrator, err := NewMigrationEngine(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrator.apply(1, migrationV1DDLs); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO registrations(id) VALUES ('legacy');
		INSERT INTO chats(id, owner_registration_id, title) VALUES ('chat', 'legacy', 'Legacy chat');
		INSERT INTO messages(id, chat_id, author_id, role, content, sequence_no)
		VALUES ('message', 'chat', 'legacy', 1, 'Before v2', 1);
	`); err != nil {
		t.Fatal(err)
	}
	if err := migrator.Run(); err != nil {
		t.Fatal(err)
	}
	var content string
	var indexed, episodes int
	if err := db.QueryRow(`SELECT content, memory_indexed, (SELECT count(*) FROM memory_episodes)
		FROM messages WHERE id = 'message';`).Scan(&content, &indexed, &episodes); err != nil {
		t.Fatal(err)
	}
	if content != "Before v2" || indexed != 0 || episodes != 0 {
		t.Fatalf("unexpected upgrade state: %q, indexed=%d, episodes=%d", content, indexed, episodes)
	}
}

func TestMigrationEngine_UpgradeV2PreservesToolCatalog(t *testing.T) {
	db := newTestEngine(t).DB()
	migrator, _ := NewMigrationEngine(db)
	if err := migrator.apply(1, migrationV1DDLs); err != nil {
		t.Fatal(err)
	}
	if err := migrator.apply(2, migrationV2DDLs); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO registrations(id) VALUES ('legacy');
		INSERT INTO tools(id, registration_id, name, description)
		VALUES ('entry', 'legacy', 'example.lookup', 'Existing catalog entry');
	`); err != nil {
		t.Fatal(err)
	}
	if err := migrator.Run(); err != nil {
		t.Fatal(err)
	}
	repo, _ := NewToolRepository(db)
	entry, err := repo.FindByID("entry")
	if err != nil || entry.RegistrationID != "legacy" || entry.Description != "Existing catalog entry" || len(entry.revision) != 32 {
		t.Fatalf("catalog entry after upgrade: %+v, %v", entry, err)
	}
	if err := migrator.Run(); err != nil {
		t.Fatal(err)
	}
	again, err := repo.FindByID("entry")
	if err != nil || again.revision != entry.revision {
		t.Fatalf("re-running migration changed revision: %+v, %v", again, err)
	}
}

func TestMigrationEngine_TableSchema(t *testing.T) {
	engine := newTestEngine(t)

	migrator, err := NewMigrationEngine(engine.DB())
	if err != nil {
		t.Fatalf("falha no NewMigrationEngine: %v", err)
	}
	if err := migrator.Run(); err != nil {
		t.Fatalf("falha no Run(): %v", err)
	}

	db := engine.DB()

	t.Run("messages possui author_type e author_id", func(t *testing.T) {

		_, err := db.Exec(`
			INSERT INTO registrations (id) VALUES ('reg-test');
		`)
		if err != nil {
			t.Fatalf("falha ao inserir registration: %v", err)
		}
		_, err = db.Exec(`
			INSERT INTO chats (id, owner_registration_id, title) VALUES ('chat-test', 'reg-test', 'Teste');
		`)
		if err != nil {
			t.Fatalf("falha ao inserir chat: %v", err)
		}
		_, err = db.Exec(`
			INSERT INTO messages (id, chat_id, author_type, author_id, role, content, sequence_no)
			VALUES ('msg-test', 'chat-test', 1, 'reg-test', 1, 'Olá', 1);
		`)
		if err != nil {
			t.Fatalf("tabela messages não possui author_type/author_id ou campos obrigatórios: %v", err)
		}
	})

	t.Run("tools possui campo version com default 1.0.0", func(t *testing.T) {

		_, err := db.Exec(`
			INSERT INTO tools (id, registration_id, name, description)
			VALUES ('tool-test', 'reg-test', 'minha-tool', 'Descrição da tool');
		`)
		if err != nil {
			t.Fatalf("falha ao inserir tool: %v", err)
		}
		var version string
		if err := db.QueryRow(`SELECT version FROM tools WHERE id = 'tool-test'`).Scan(&version); err != nil {
			t.Fatalf("falha ao consultar version da tool: %v", err)
		}
		if version != "1.0.0" {
			t.Fatalf("esperava version == '1.0.0', obteve: %q", version)
		}
	})
}

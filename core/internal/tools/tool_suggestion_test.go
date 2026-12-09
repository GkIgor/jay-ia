package tools

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSuggestionInboxCapsStorageAndDoesNotWaitForLock(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	inbox := newSuggestionInbox("owner_fixture")
	fields := SuggestionFields()
	var first, rejected toolSuggestion
	count := 0
	for _, operation := range fields[0].Choices {
		for _, subject := range fields[1].Choices {
			for _, purpose := range fields[2].Choices {
				entry := toolSuggestion{Operation: operation, Subject: subject, Purpose: purpose, Benefit: "reduce_latency"}
				switch count {
				case 0:
					first = entry
				case maxSuggestions:
					rejected = entry
				}
				if count < maxSuggestions && inbox.record(t.Context(), entry) != SuggestionRecorded {
					t.Fatalf("suggestion %d was not recorded", count)
				}
				count++
			}
		}
	}
	if inbox.record(t.Context(), rejected) != SuggestionUnavailable || inbox.record(t.Context(), first) != SuggestionDuplicate {
		t.Fatal("full inbox changed or failed to recognize a duplicate")
	}
	entries, err := loadSuggestions(filepath.Join(inbox.dir, inbox.key+".json"))
	if err != nil || len(entries) != maxSuggestions {
		t.Fatalf("inbox contained %d entries, error %v", len(entries), err)
	}
	lock, err := openSuggestionFile(filepath.Join(inbox.dir, inbox.key+".lock"), unix.O_RDWR)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if status := inbox.record(t.Context(), first); status != SuggestionUnavailable {
		t.Fatalf("busy inbox returned %q", status)
	}

	other := newSuggestionInbox("another_owner_fixture")
	if other.key == inbox.key || other.record(t.Context(), first) != SuggestionRecorded {
		t.Fatal("owner inbox did not stay isolated")
	}
	if info, err := os.Stat(other.dir); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("the owner inbox directory was not private")
	}
}

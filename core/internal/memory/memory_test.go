package memory_test

import (
	"errors"
	"testing"

	"github.com/GkIgor/jay-ia/core/internal/memory"
)

func TestInMemoryStore_GetPutDelete(t *testing.T) {
	store := memory.NewInMemoryStore()

	val, err := store.Get("nonexistent")
	if !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("expected memory.ErrNotFound, got %v", err)
	}
	if val != nil {
		t.Fatalf("expected nil value, got %v", val)
	}

	err = store.Put("key1", "value1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	val, err = store.Get("key1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if val != "value1" {
		t.Fatalf("expected value1, got %v", val)
	}

	err = store.Put("key1", "value2")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	val, err = store.Get("key1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if val != "value2" {
		t.Fatalf("expected value2, got %v", val)
	}

	err = store.Delete("key1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	val, err = store.Get("key1")
	if !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("expected memory.ErrNotFound, got %v", err)
	}
	if val != nil {
		t.Fatalf("expected nil value, got %v", val)
	}

	err = store.Delete("key1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestMemoryStoreInterface(t *testing.T) {

	var _ memory.MemoryStore = memory.NewInMemoryStore()
}

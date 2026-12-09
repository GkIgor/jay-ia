package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	maxSuggestions    = 128
	maxSuggestionFile = 32 << 10
)

type suggestionInbox struct {
	dir string
	key string
}

func newSuggestionInbox(owner string) suggestionInbox {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(home) {
			return suggestionInbox{}
		}
		data = filepath.Join(home, ".local", "share")
	}
	if !filepath.IsAbs(data) {
		return suggestionInbox{}
	}
	return suggestionInbox{
		dir: filepath.Join(data, "jay", "tool-feedback"),
		key: fmt.Sprintf("%x", sha256.Sum256([]byte(owner))),
	}
}

func (s suggestionInbox) record(ctx context.Context, suggestion toolSuggestion) string {
	if s.dir == "" || ctx.Err() != nil || os.MkdirAll(s.dir, 0700) != nil {
		return SuggestionUnavailable
	}
	info, err := os.Lstat(s.dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !suggestionFileOwner(info, false) {
		return SuggestionUnavailable
	}

	lock, err := openSuggestionFile(filepath.Join(s.dir, s.key+".lock"), unix.O_CREAT|unix.O_RDWR)
	if err != nil {
		return SuggestionUnavailable
	}
	defer lock.Close()
	if unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return SuggestionUnavailable
	}

	path := filepath.Join(s.dir, s.key+".json")
	entries, err := loadSuggestions(path)
	if err != nil || ctx.Err() != nil {
		return SuggestionUnavailable
	}

	if slices.Contains(entries, suggestion) {
		return SuggestionDuplicate
	}
	if len(entries) >= maxSuggestions || !s.save(ctx, path, append(entries, suggestion)) {
		return SuggestionUnavailable
	}
	return SuggestionRecorded
}

func openSuggestionFile(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}

	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || !suggestionFileOwner(info, true) {
		_ = file.Close()
		return nil, errors.New("tool suggestion inbox requires a private regular file")
	}
	return file, nil
}

func suggestionFileOwner(info os.FileInfo, singleLink bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && (!singleLink || st.Nlink == 1)
}

func loadSuggestions(path string) ([]toolSuggestion, error) {
	file, err := openSuggestionFile(path, unix.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxSuggestionFile+1))
	if err != nil || len(data) > maxSuggestionFile {
		return nil, errors.New("unreadable or oversized tool suggestion inbox")
	}

	var entries []toolSuggestion
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&entries) != nil || entries == nil || len(entries) > maxSuggestions ||
		decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid or oversized tool suggestion inbox")
	}

	for _, entry := range entries {
		canonical, ok := parseToolSuggestion(map[string]any{
			"operation": entry.Operation, "subject": entry.Subject, "purpose": entry.Purpose, "benefit": entry.Benefit,
		})
		if !ok || canonical != entry {
			return nil, errors.New("invalid stored tool suggestion")
		}
	}
	return entries, nil
}

func (s suggestionInbox) save(ctx context.Context, path string, entries []toolSuggestion) bool {
	payload, err := json.Marshal(entries)
	if err != nil || len(payload)+1 > maxSuggestionFile || ctx.Err() != nil {
		return false
	}

	file, err := os.CreateTemp(s.dir, ".suggestion-")
	if err != nil {
		return false
	}
	defer os.Remove(file.Name())
	defer file.Close()

	if _, err := file.Write(append(payload, '\n')); err != nil {
		return false
	}
	if file.Sync() != nil || file.Close() != nil || ctx.Err() != nil {
		return false
	}

	return os.Rename(file.Name(), path) == nil
}

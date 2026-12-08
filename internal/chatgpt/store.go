package chatgpt

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const maxStoreBytes = 4 << 20

type account struct {
	ClientID  string    `json:"client_id"`
	Subject   string    `json:"subject"`
	Email     string    `json:"email,omitempty"`
	IDToken   string    `json:"id_token,omitempty"`
	Access    string    `json:"access_token,omitempty"`
	Refresh   string    `json:"refresh_token,omitempty"`
	Scope     string    `json:"scope,omitempty"`
	Expires   time.Time `json:"expires_at"`
	RefreshAt time.Time `json:"earliest_refresh_at"`
}

type state struct {
	HostID   string             `json:"ext_agent_host_id"`
	Active   string             `json:"active_client_id"`
	Accounts map[string]account `json:"accounts"`
}

type fileStore struct{ dir string }

func privateDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("directory must be owned by the current user and have mode 0700")
	}
	return nil
}

func RequirePrivateRuntime() error {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) || privateDirectory(dir) != nil || privateDirectory(filepath.Join(dir, "jay")) != nil {
		return errors.New("chatgpt provider requires private, owner-only XDG_RUNTIME_DIR and XDG_RUNTIME_DIR/jay directories (0700)")
	}
	return nil
}

func (s fileStore) locked(ctx context.Context, action func(*state) error) error {
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return errors.New("cannot create Jay ChatGPT credential directory")
	}
	if err := privateDirectory(s.dir); err != nil {
		return errors.New("Jay ChatGPT credential directory must be local, owner-only and have mode 0700")
	}
	lock, err := protectedFile(filepath.Join(s.dir, "session.lock"), unix.O_CREAT|unix.O_RDWR)
	if err != nil {
		return errors.New("cannot open protected Jay ChatGPT session lock")
	}
	defer lock.Close()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			return errors.New("cannot lock Jay ChatGPT credentials")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	current, err := s.load()
	if err != nil {
		return err
	}
	return action(&current)
}

func protectedFile(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		file.Close()
		return nil, errors.New("credential file must be an owner-only regular file")
	}
	return file, nil
}

func (s fileStore) load() (state, error) {
	current := state{Accounts: make(map[string]account)}
	file, err := protectedFile(filepath.Join(s.dir, "session.json"), unix.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return current, nil
	}
	if err != nil {
		return state{}, errors.New("Jay ChatGPT credentials require a regular owner-only file (0600)")
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxStoreBytes+1))
	if err != nil || len(body) > maxStoreBytes || json.Unmarshal(body, &current) != nil || current.Accounts == nil {
		return state{}, errors.New("cannot read Jay ChatGPT credential record")
	}
	return current, nil
}

func (s fileStore) save(current *state) error {
	data, err := json.Marshal(current)
	if err != nil || len(data) > maxStoreBytes {
		return errors.New("cannot encode Jay ChatGPT credential record")
	}
	tmp, err := os.CreateTemp(s.dir, ".session-*")
	if err != nil {
		return errors.New("cannot create protected Jay ChatGPT credential record")
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(data); err != nil {
		return errors.New("cannot write Jay ChatGPT credentials")
	}
	if err := tmp.Sync(); err != nil {
		return errors.New("cannot sync Jay ChatGPT credentials")
	}
	if err := tmp.Close(); err != nil {
		return errors.New("cannot close Jay ChatGPT credentials")
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, "session.json")); err != nil {
		return errors.New("cannot replace Jay ChatGPT credentials")
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return errors.New("cannot open Jay ChatGPT credential directory for sync")
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return errors.New("cannot sync Jay ChatGPT credential directory")
	}
	return nil
}

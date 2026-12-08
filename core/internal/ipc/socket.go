package ipc

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

var ErrSocketInUse = errors.New("IPC socket is already in use")

func getSocketPath() string {
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		return filepath.Join(runtimeDir, "jay", "jay.sock")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/jay/jay.sock"
	}
	return filepath.Join(home, ".jay", "jay.sock")
}

func reserveSocket(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("failed to create IPC directory: %w", err)
	}

	lockPath := path + ".lock"
	fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to open IPC lock %s: %w", lockPath, err)
	}
	lock := os.NewFile(uintptr(fd), lockPath)
	if err := lockSocket(lock, path); err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	return lock, nil
}

func lockSocket(lock *os.File, path string) error {
	info, err := lock.Stat()
	if err != nil {
		return fmt.Errorf("failed to inspect IPC lock: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("IPC lock %s must be a regular file", lock.Name())
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return fmt.Errorf("%w: %s", ErrSocketInUse, path)
		}
		return fmt.Errorf("failed to acquire IPC lock: %w", err)
	}
	return removeOrphanSocket(path)
}

func removeOrphanSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to inspect IPC socket %s: %w", path, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("expected a Unix socket at %s", path)
	}

	conn, err := net.DialTimeout("unix", path, 250*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("%w: %s", ErrSocketInUse, path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !errors.Is(err, unix.ECONNREFUSED) {
		return fmt.Errorf("could not establish whether IPC socket %s is orphaned: %w", path, err)
	}

	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to recheck IPC socket %s: %w", path, err)
	}
	if !os.SameFile(info, current) {
		return fmt.Errorf("IPC socket changed during startup: %s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to remove orphaned IPC socket %s: %w", path, err)
	}
	return nil
}

package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/gofrs/flock"
)

func rejectSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝通过符号链接读写密钥库: %s", path)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (m *Manager) lockStore() error {
	if m.fileLock == nil {
		m.fileLock = flock.New(m.storePath + ".lock")
	}
	ok, err := m.fileLock.TryLock()
	if err != nil {
		return fmt.Errorf("无法锁定密钥库: %w", err)
	}
	if !ok {
		return errors.New("密钥库已被其他实例锁定")
	}
	return nil
}

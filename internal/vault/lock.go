package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

const maxStoreSize = 16 << 20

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

func readStore(path string) ([]byte, error) {
	if err := rejectSymlink(path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxStoreSize {
		return nil, errors.New("密钥库文件无效或过大")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, errors.New("密钥库文件在读取时已被替换")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxStoreSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxStoreSize {
		return nil, errors.New("密钥库文件无效或过大")
	}
	return raw, nil
}

func fileSHA256(path string) (string, error) {
	raw, err := readStore(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func writePrivate(path string, raw []byte) error {
	if err := rejectSymlink(path); err != nil {
		return err
	}
	if len(raw) > maxStoreSize {
		return errors.New("密钥库文件无效或过大")
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".wallet-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	if d, e := os.Open(dir); e == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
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

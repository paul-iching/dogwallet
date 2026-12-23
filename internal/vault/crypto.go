package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"

	"dogwallet/internal/model"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
)

const (
	pbkdf2Iterations = 100_000
	argon2MemoryKiB  = 64 * 1024
	argon2TimeCost   = 3
	argon2Parallel   = 4
	argon2KeyLen     = 32
	gcmNonceSize     = 12
	kdfSaltSize      = 16
)

func EncryptData(plaintext []byte, password string) (model.EncryptedBlob, error) {
	return encryptArgon2id(plaintext, normalizePassword(password))
}

func encryptArgon2id(plaintext []byte, password string) (model.EncryptedBlob, error) {
	salt := make([]byte, kdfSaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return model.EncryptedBlob{}, err
	}
	key := argon2.IDKey([]byte(password), salt, argon2TimeCost, argon2MemoryKiB, argon2Parallel, argon2KeyLen)
	defer clear(key)
	nonce, ciphertext, err := sealAESGCM(key, plaintext)
	if err != nil {
		return model.EncryptedBlob{}, err
	}
	return model.EncryptedBlob{
		KDF:           model.KDFArgon2id,
		SaltHex:       hex.EncodeToString(salt),
		NonceHex:      hex.EncodeToString(nonce),
		CiphertextHex: hex.EncodeToString(ciphertext),
		MemoryKiB:     argon2MemoryKiB,
		TimeCost:      argon2TimeCost,
		Parallelism:   argon2Parallel,
	}, nil
}

func encryptPBKDF2(plaintext []byte, password string) (model.EncryptedBlob, error) {
	salt := make([]byte, kdfSaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return model.EncryptedBlob{}, err
	}
	key := pbkdf2.Key([]byte(password), salt, pbkdf2Iterations, 32, sha512.New)
	defer clear(key)
	nonce, ciphertext, err := sealAESGCM(key, plaintext)
	if err != nil {
		return model.EncryptedBlob{}, err
	}
	return model.EncryptedBlob{
		KDF:           model.KDFPBKDF2,
		SaltHex:       hex.EncodeToString(salt),
		NonceHex:      hex.EncodeToString(nonce),
		CiphertextHex: hex.EncodeToString(ciphertext),
		Iterations:    pbkdf2Iterations,
	}, nil
}

func DecryptData(blob model.EncryptedBlob, password string) ([]byte, error) {
	return decryptData(blob, normalizePassword(password))
}

func decryptData(blob model.EncryptedBlob, password string) ([]byte, error) {
	if len(blob.SaltHex) != 32 || len(blob.NonceHex) != 24 || len(blob.CiphertextHex) < 32 || len(blob.CiphertextHex) > 8192 {
		return nil, errors.New("密钥库参数或密文长度无效")
	}
	salt, err := hex.DecodeString(blob.SaltHex)
	if err != nil {
		return nil, err
	}
	nonce, err := hex.DecodeString(blob.NonceHex)
	if err != nil {
		return nil, err
	}
	ciphertext, err := hex.DecodeString(blob.CiphertextHex)
	if err != nil {
		return nil, err
	}
	key, err := deriveKey(blob, password, salt)
	if err != nil {
		return nil, err
	}
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("解锁密码错误或密文已损坏")
	}
	return plain, nil
}

func deriveKey(blob model.EncryptedBlob, password string, salt []byte) ([]byte, error) {
	switch blob.KDF {
	case "", model.KDFPBKDF2:
		iters := blob.Iterations
		if iters <= 0 {
			iters = pbkdf2Iterations
		}
		return pbkdf2.Key([]byte(password), salt, iters, 32, sha512.New), nil
	case model.KDFArgon2id:
		mem := blob.MemoryKiB
		if mem == 0 {
			mem = argon2MemoryKiB
		}
		timeCost := blob.TimeCost
		if timeCost == 0 {
			timeCost = argon2TimeCost
		}
		par := blob.Parallelism
		if par == 0 {
			par = argon2Parallel
		}
		if mem > 256*1024 {
			return nil, errors.New("密钥派生参数超出安全范围")
		}
		return argon2.IDKey([]byte(password), salt, timeCost, mem, par, argon2KeyLen), nil
	default:
		return nil, errors.New("不支持的密钥派生算法")
	}
}

func sealAESGCM(key, plaintext []byte) (nonce, ciphertext []byte, err error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, nil)
	return nonce, ciphertext, nil
}

func isArgon2Blob(blob model.EncryptedBlob) bool {
	return blob.KDF == model.KDFArgon2id
}

func clear(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

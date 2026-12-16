package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const tokenEncKeyFile = "token-enc.key"

// TokenKeyUnavailableError mirrors the Node TokenEncKeyUnavailableError (key missing/corrupt).
type TokenKeyUnavailableError struct{ Message string }

func (e *TokenKeyUnavailableError) Error() string { return e.Message }

func parseKeyHex(raw, source string) ([]byte, error) {
	hexStr := strings.TrimSpace(raw)
	if len(hexStr) != 64 {
		return nil, &TokenKeyUnavailableError{Message: fmt.Sprintf("%s 必须是 32 字节 hex（64 个十六进制字符）；当前长度 %d", source, len(hexStr))}
	}
	key, err := hex.DecodeString(hexStr)
	if err != nil || len(key) != 32 {
		return nil, &TokenKeyUnavailableError{Message: fmt.Sprintf("%s 必须是 32 字节 hex（64 个十六进制字符）", source)}
	}
	return key, nil
}

// resolveTokenKey follows the original precedence: env TOKEN_ENC_KEY, then <DATA_DIR>/token-enc.key (created 0600 lazily).
func resolveTokenKey(dataDir string) ([]byte, error) {
	if fromEnv := strings.TrimSpace(os.Getenv("TOKEN_ENC_KEY")); fromEnv != "" {
		return parseKeyHex(fromEnv, "TOKEN_ENC_KEY")
	}
	file := filepath.Join(dataDir, tokenEncKeyFile)
	raw, err := os.ReadFile(file)
	if err == nil {
		return parseKeyHex(string(raw), file)
	}
	if !os.IsNotExist(err) {
		return nil, &TokenKeyUnavailableError{Message: fmt.Sprintf("无法读取密钥文件 %s（%v）。请检查数据目录权限，或改用 env TOKEN_ENC_KEY。", file, err)}
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, &TokenKeyUnavailableError{Message: fmt.Sprintf("无法创建密钥文件 %s（%v）", file, err)}
	}
	hexKey := hex.EncodeToString(key)
	if err := os.WriteFile(file, []byte(hexKey+"\n"), 0o600); err != nil {
		return nil, &TokenKeyUnavailableError{Message: fmt.Sprintf("无法创建密钥文件 %s（%v）", file, err)}
	}
	_ = os.Chmod(file, 0o600)
	return parseKeyHex(hexKey, file)
}

// encryptToken produces base64(nonce(12) || tag(16) || ciphertext), byte-compatible with Node's format.
func (a *App) encryptToken(plaintext string) (string, error) {
	key, err := resolveTokenKey(a.cfg.DataDir)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), nil)
	// Go's Seal appends ciphertext || tag; Node format is nonce || tag || ciphertext.
	tagStart := len(sealed) - gcm.Overhead()
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed[tagStart:]...)
	out = append(out, sealed[:tagStart]...)
	return base64.StdEncoding.EncodeToString(out), nil
}

func (a *App) decryptToken(payload string) (string, error) {
	key, err := resolveTokenKey(a.cfg.DataDir)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", &TokenKeyUnavailableError{Message: "密文不是合法的 base64 —— 数据可能已损坏。"}
	}
	if len(raw) <= 12+16 {
		return "", &TokenKeyUnavailableError{Message: "密文长度异常 —— 数据可能已损坏。"}
	}
	nonce := raw[:12]
	tag := raw[12:28]
	ciphertext := raw[28:]
	combined := make([]byte, 0, len(ciphertext)+len(tag))
	combined = append(combined, ciphertext...)
	combined = append(combined, tag...)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nonce, combined, nil)
	if err != nil {
		return "", &TokenKeyUnavailableError{Message: "解密失败：当前密钥与密文不匹配（密钥文件被替换或密文损坏）。恢复原密钥文件或原 TOKEN_ENC_KEY 后可再次查看；鉴权不受影响。"}
	}
	return string(plain), nil
}

// ---- Argon2id PHC hashing (matches @node-rs/argon2 defaults: m=19456,t=2,p=1, 32-byte hash) ----

const argonMemory uint32 = 19456
const argonTime uint32 = 2
const argonThreads uint8 = 1
const argonKeyLen uint32 = 32

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != 19 {
		return false
	}
	var memory, timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &timeCost, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// timingEqualizerHash is a real argon2id hash used to equalize timing for unknown usernames.
const timingEqualizerHash = "$argon2id$v=19$m=19456,t=2,p=1$GWKIms+IwOIEa45Pxql1tg$irSkNa/Sk9CYcwx/Q10RYFCLcCaCOHvC3Z9jVFGYKfw"

func randomSessionToken() string { return randomToken(32) }

func parsePositiveID(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 {
		return 0, notFound()
	}
	return n, nil
}

func parseBoundedInt(raw string, fallback, min, max int, field string) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min {
		return 0, invalidBody(map[string]any{"path": field, "message": fmt.Sprintf("期望 >= %d 的整数，实际 %q", min, raw)})
	}
	if n > max {
		n = max
	}
	return n, nil
}

var errTokenKeyMissing = errors.New("token encryption key unavailable")

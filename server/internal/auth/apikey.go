package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"strings"
)

const (
	apiKeyHeader = "spk_"
	prefixLen    = 8
	secretLen    = 32
	urlSafeChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
)

// GenerateAPIKey creates a new agent API key of the form spk_<8>_<32> and its SHA-256 hash.
// Rule R-A2, R-A4: docs/spec/04-domain-rules.md §4.1.
func GenerateAPIKey() (fullKey string, prefix string, keyHash []byte, err error) {
	prefix, err = randomURLSafe(prefixLen)
	if err != nil {
		return "", "", nil, fmt.Errorf("generate api key prefix: %w", err)
	}
	secret, err := randomURLSafe(secretLen)
	if err != nil {
		return "", "", nil, fmt.Errorf("generate api key secret: %w", err)
	}
	fullKey = apiKeyHeader + prefix + "_" + secret
	return fullKey, prefix, HashAPIKey(fullKey), nil
}

// ParseAPIKey validates spk_<8>_<32> format and returns the 8-character prefix.
func ParseAPIKey(token string) (string, bool) {
	if !strings.HasPrefix(token, apiKeyHeader) {
		return "", false
	}
	rest := strings.TrimPrefix(token, apiKeyHeader)
	if len(rest) != prefixLen+1+secretLen || rest[prefixLen] != '_' {
		return "", false
	}
	prefix := rest[:prefixLen]
	secret := rest[prefixLen+1:]
	if !isURLSafe(prefix) || !isURLSafe(secret) {
		return "", false
	}
	return prefix, true
}

// HashAPIKey returns the SHA-256 digest of the full API key string.
func HashAPIKey(fullKey string) []byte {
	sum := sha256.Sum256([]byte(fullKey))
	return sum[:]
}

// CompareAPIKeyHash compares two key hashes in constant time (R-A2).
func CompareAPIKeyHash(a, b []byte) bool {
	if len(a) != sha256.Size || len(b) != sha256.Size {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

// RandomToken generates a URL-safe random token of length n (used for invitations and keys).
func RandomToken(n int) (string, error) {
	return randomURLSafe(n)
}

func randomURLSafe(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("read crypto rand: %w", err)
	}
	out := make([]byte, n)
	for i, b := range raw {
		out[i] = urlSafeChars[int(b)&63]
	}
	return string(out), nil
}

func isURLSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

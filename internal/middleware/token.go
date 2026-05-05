package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

var secretKey = []byte(EnvOrDefault("ADMIN_SECRET_KEY", "rbi-super-secret-key-12345"))

// EnvOrDefault returns an environment variable or a default value
func EnvOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

// GenerateToken generates an HMAC-signed token for a given username
func GenerateToken(username string) string {
	h := hmac.New(sha256.New, secretKey)

	// Create payload with an expiration time of 24 hours
	expiresAt := time.Now().Add(24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s|%d", username, expiresAt)

	h.Write([]byte(payload))
	signature := hex.EncodeToString(h.Sum(nil))

	return fmt.Sprintf("%s|%s", payload, signature)
}

// ValidateToken returns true if the token is valid, has not expired, and has a correct signature.
func ValidateToken(token string) bool {
	var username string
	var expiresAt int64
	var signature string

	parts := strings.Split(token, "|")
	if len(parts) != 3 {
		return false
	}

	username = parts[0]
	var err error
	if expiresAt, err = strconv.ParseInt(parts[1], 10, 64); err != nil {
		return false
	}
	signature = parts[2]

	// Check expiration
	if time.Now().Unix() > expiresAt {
		return false
	}

	// Verify signature
	h := hmac.New(sha256.New, secretKey)
	payload := fmt.Sprintf("%s|%d", username, expiresAt)
	h.Write([]byte(payload))
	expectedSignature := hex.EncodeToString(h.Sum(nil))

	return hmac.Equal([]byte(signature), []byte(expectedSignature))
}

// ExtractUserFromToken securely retrieves the username from a validated token
func ExtractUserFromToken(token string) string {
	parts := strings.Split(token, "|")
	if len(parts) >= 1 {
		return parts[0]
	}
	return ""
}

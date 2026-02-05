package crypto

import (
	"crypto/sha256"
	"encoding/hex"
)

// HashString generates a SHA-256 hash of the input string
func HashString(input string) string {
	hash := sha256.Sum256([]byte(input))
	return hex.EncodeToString(hash[:])
}

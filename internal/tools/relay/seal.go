package relay

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
)

// KeySize is the length of the key in bytes; its file holds it as hex.
const KeySize = 32

// Box encrypts the webhook tokens and GitHub secrets that the hub stores, with AES-256-GCM.
type Box struct {
	aead cipher.AEAD
}

// ParseKey reads a key file's content: 64 hex characters, surrounding white space ignored.
func ParseKey(content []byte) ([]byte, error) {
	key, err := hex.DecodeString(strings.TrimSpace(string(content)))
	if err != nil || len(key) != KeySize {
		return nil, errors.New("the key must be 64 hex characters")
	}
	return key, nil
}

// NewKey returns a random key as hex.
func NewKey() string {
	return hex.EncodeToString(randomBytes(KeySize))
}

func NewBox(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, errors.New("the key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plain for the named value; Open needs the same name.
func (b *Box) Seal(plain []byte, name string) []byte {
	nonce := randomBytes(b.aead.NonceSize())
	return b.aead.Seal(nonce, nonce, plain, []byte(name))
}

func (b *Box) Open(sealed []byte, name string) ([]byte, error) {
	size := b.aead.NonceSize()
	if len(sealed) < size {
		return nil, errors.New("sealed value too short")
	}
	return b.aead.Open(nil, sealed[:size], sealed[size:], []byte(name))
}

// TokenName names a connection's webhook token for Seal and Open.
func TokenName(connectionID string) string { return "webhook-token:" + connectionID }

// SecretName names a connection's GitHub secret for Seal and Open.
func SecretName(connectionID string) string { return "secret:" + connectionID }

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

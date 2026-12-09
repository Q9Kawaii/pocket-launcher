package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
)

var b64 = base64.RawURLEncoding

// keys holds everything derived from the pairing secret K.
type keys struct {
	pcToken  []byte // raw 32 bytes
	deviceID string // b64u(SHA256(pcToken))
	encKey   []byte // AES-256-GCM key
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func deriveKeys(k []byte) keys {
	tok := hmacSHA256(k, "pl-pc-auth-v1")
	sum := sha256.Sum256(tok)
	return keys{
		pcToken:  tok,
		deviceID: b64.EncodeToString(sum[:]),
		encKey:   hmacSHA256(k, "pl-enc-v1"),
	}
}

func newSecret() ([]byte, error) {
	k := make([]byte, 32)
	_, err := rand.Read(k)
	return k, err
}

func randomID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return b64.EncodeToString(b)
}

// envelope is the WebSocket text frame exchanged with the phone.
type envelope struct {
	V int    `json:"v"`
	N string `json:"n"`
	C string `json:"c"`
}

func newGCM(encKey []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// sealWithNonce encrypts plaintext with a given nonce (tests use a fixed one).
func sealWithNonce(k keys, nonce, plaintext []byte) (envelope, error) {
	g, err := newGCM(k.encKey)
	if err != nil {
		return envelope{}, err
	}
	ct := g.Seal(nil, nonce, plaintext, []byte(k.deviceID))
	return envelope{V: 1, N: b64.EncodeToString(nonce), C: b64.EncodeToString(ct)}, nil
}

func seal(k keys, plaintext []byte) ([]byte, error) {
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	env, err := sealWithNonce(k, nonce, plaintext)
	if err != nil {
		return nil, err
	}
	return json.Marshal(env)
}

func open(k keys, env envelope) ([]byte, error) {
	if env.V != 1 {
		return nil, errors.New("bad version")
	}
	nonce, err := b64.DecodeString(env.N)
	if err != nil || len(nonce) != 12 {
		return nil, errors.New("bad nonce")
	}
	ct, err := b64.DecodeString(env.C)
	if err != nil {
		return nil, errors.New("bad ciphertext")
	}
	g, err := newGCM(k.encKey)
	if err != nil {
		return nil, err
	}
	return g.Open(nil, nonce, ct, []byte(k.deviceID))
}

// seenSet remembers message ids for the current session to stop replays.
type seenSet struct {
	mu sync.Mutex
	m  map[string]struct{}
}

func newSeenSet() *seenSet { return &seenSet{m: map[string]struct{}{}} }

// add returns false if id was already seen.
func (s *seenSet) add(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[id]; ok {
		return false
	}
	s.m[id] = struct{}{}
	return true
}

// size returns how many ids are remembered.
func (s *seenSet) size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.m)
}

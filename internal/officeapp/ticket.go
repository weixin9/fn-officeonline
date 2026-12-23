package officeapp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

type ticketPayload struct {
	Path  string `json:"p"`
	Name  string `json:"n"`
	UID   string `json:"u"`
	Exp   int64  `json:"e"`
	Nonce string `json:"o"`
}

func signTicket(secret []byte, payload ticketPayload) (string, error) {
	if payload.Nonce == "" {
		buf := make([]byte, 8)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		payload.Nonce = hex.EncodeToString(buf)
	}
	if payload.Exp == 0 {
		payload.Exp = time.Now().Add(ticketTTLSeconds * time.Second).Unix()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func verifyTicket(secret []byte, token string) (ticketPayload, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return ticketPayload{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ticketPayload{}, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ticketPayload{}, false
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return ticketPayload{}, false
	}
	var payload ticketPayload
	if json.Unmarshal(raw, &payload) != nil {
		return ticketPayload{}, false
	}
	if payload.Exp < time.Now().Unix() || payload.Path == "" {
		return ticketPayload{}, false
	}
	return payload, true
}

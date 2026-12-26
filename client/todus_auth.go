package client

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	authURL     = "https://auth.todus.cu/v2/auth/token"
	phoneSecret = "fake1234567890abcdef12345678"
	xmppHost    = "im.todus.cu"
	xmppPort    = 1756
	turnJID     = "tturn@im.todus.cu"
)

type TurnCreds struct {
	URIs     []string `json:"uris"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	TTL      int64    `json:"ttl"`
}

type turnURI struct {
	Proto string `json:"proto"`
	URI   string `json:"uri"`
}

type turnCredsRaw struct {
	URIs     []turnURI `json:"uris"`
	Username string    `json:"username"`
	Password string    `json:"password"`
	TTL      int64     `json:"ttl"`
}

func normalizePhone(phone string) string {
	var b strings.Builder
	for _, c := range phone {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	cleaned := b.String()
	switch {
	case len(cleaned) == 10 && strings.HasPrefix(cleaned, "53"):
		return cleaned
	case len(cleaned) == 12 && strings.HasPrefix(cleaned, "53"):
		return cleaned[2:]
	case len(cleaned) == 8:
		return "53" + cleaned
	default:
		return cleaned
	}
}

func buildJID(phone string) string {
	return normalizePhone(phone) + "@im.todus.cu"
}

func sf(fieldNumber int, value string) []byte {
	data := []byte(value)
	tag := byte((fieldNumber << 3) | 2)
	return append(append([]byte{tag}, varint(uint64(len(data)))...), data...)
}

func varint(v uint64) []byte {
	var out []byte
	for v > 0x7f {
		out = append(out, byte((v&0x7f)|0x80))
		v >>= 7
	}
	return append(out, byte(v&0x7f))
}

func loginWithPhoneOnly(phone string) (string, error) {
	p := normalizePhone(phone)
	body := append(sf(1, p), sf(2, phoneSecret)...)
	req, err := http.NewRequest("POST", authURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/octet-stream")
	req.Header.Set("user-agent", "ToDus 2.1.1")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("login HTTP: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("login HTTP %d: %s", resp.StatusCode, string(raw))
	}
	re := regexp.MustCompile(`eyJ[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+`)
	m := re.Find(raw)
	if m == nil {
		return "", fmt.Errorf("JWT no encontrado")
	}
	return string(m), nil
}

func md5Hex(s string) string {
	h := md5.Sum([]byte(s))
	return fmt.Sprintf("%x", h)
}

func randomID(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}

func escapeXML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "'", "&apos;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

func unescapeXML(s string) string {
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&apos;", "'")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

func jwtExp(token string) int64 {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return 0
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0
	}
	var j map[string]interface{}
	if err := json.Unmarshal(payload, &j); err != nil {
		return 0
	}
	if v, ok := j["exp"].(float64); ok {
		return int64(v)
	}
	return 0
}

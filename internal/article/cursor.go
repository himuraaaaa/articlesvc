package article

import (
	"encoding/base64"
	"strings"
	"time"
)

func EncodeCursor(c Cursor) string {
	payload := c.CreatedAt.UTC().Format(time.RFC3339Nano) + "\n" + c.ID
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func DecodeCursor(value string) (*Cursor, error) {
	payload, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, ErrInvalid
	}

	createdAtValue, id, ok := strings.Cut(string(payload), "\n")
	if !ok || id == "" {
		return nil, ErrInvalid
	}
	createdAt, err := time.Parse(time.RFC3339Nano, createdAtValue)
	if err != nil || createdAt.IsZero() {
		return nil, ErrInvalid
	}

	return &Cursor{CreatedAt: createdAt, ID: id}, nil
}

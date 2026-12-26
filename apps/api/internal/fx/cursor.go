package fx

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// EncodeCursor encodes a (date, timestamp, id) position for cursor pagination.
func EncodeCursor(on, at time.Time, id uuid.UUID) string {
	s := on.Format(time.DateOnly) + "|" + at.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

// DecodeCursor reverses EncodeCursor.
func DecodeCursor(c string) (time.Time, time.Time, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, time.Time{}, uuid.Nil, err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return time.Time{}, time.Time{}, uuid.Nil, errors.New("bad cursor")
	}
	on, err1 := time.Parse(time.DateOnly, parts[0])
	at, err2 := time.Parse(time.RFC3339Nano, parts[1])
	id, err3 := uuid.Parse(parts[2])
	if err := errors.Join(err1, err2, err3); err != nil {
		return time.Time{}, time.Time{}, uuid.Nil, err
	}
	return on, at, id, nil
}

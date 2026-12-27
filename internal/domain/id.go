package domain

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"
)

// NewID generates an RFC 9562 UUIDv7 string suitable for offline-first primary keys.
func NewID() string {
	return NewIDAt(time.Now())
}

// NewIDAt generates a UUIDv7 using the supplied timestamp.
func NewIDAt(t time.Time) string {
	var b [16]byte
	ms := uint64(max(t.UnixMilli(), 0))
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)

	if _, err := rand.Read(b[6:]); err != nil {
		// crypto/rand.Read on supported OSes never fails; fallback avoids silent zero bytes.
		binary.BigEndian.PutUint64(b[8:], uint64(t.UnixNano()))
	}

	// Set version 7 (0111) and RFC 4122/9562 variant (10xx).
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80

	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	)
}

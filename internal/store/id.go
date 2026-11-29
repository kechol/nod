package store

import (
	"crypto/rand"
	"sync"
	"time"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var (
	idMu     sync.Mutex
	idLastMS uint64
	idRand   [10]byte
)

// NewID returns a ULID for t: 48 bits of Unix milliseconds followed by 80
// random bits, in Crockford base32. Within one process, IDs from the same or an
// earlier millisecond increment the previous random part, so they keep sorting
// in creation order.
func NewID(t time.Time) string {
	ms := uint64(t.UnixMilli())
	idMu.Lock()
	if ms <= idLastMS {
		ms = idLastMS
		if incrementRand() {
			ms++
			idLastMS = ms
		}
	} else {
		idLastMS = ms
		if _, err := rand.Read(idRand[:]); err != nil {
			panic("crypto/rand: " + err.Error())
		}
	}
	var b [16]byte
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (8 * (5 - i)))
	}
	copy(b[6:], idRand[:])
	idMu.Unlock()
	return encodeULID(b)
}

// incrementRand adds one to the random part and reports whether it overflowed.
func incrementRand() bool {
	for i := len(idRand) - 1; i >= 0; i-- {
		idRand[i]++
		if idRand[i] != 0 {
			return false
		}
	}
	return true
}

func encodeULID(b [16]byte) string {
	var hi, lo uint64
	for i := 0; i < 8; i++ {
		hi = hi<<8 | uint64(b[i])
		lo = lo<<8 | uint64(b[8+i])
	}
	var out [26]byte
	for i := 25; i >= 0; i-- {
		out[i] = crockford[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(out[:])
}

//go:build go1.27

// Package guid provides fast 128-bit GUID generation and manipulation backed by crypto/rand.
// It supports canonical Base64Url encoding/decoding, sequential sortable GUIDs (for PostgreSQL
// and SQL Server), and a pooled io.Reader backed by crypto/rand.
package guid

import (
	"cmp"
	cryptoRand "crypto/rand"
	"encoding"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/bits"
	"slices"
	"sync"
	"time"
	"unsafe"
	"uuid"
)

//==============================================
// Constants
//==============================================

const (
	GuidByteSize           = 16         // Size of a Guid in bytes.
	GuidBase64UrlByteSize  = 22         // Base64Url encoding of a Guid is 22 characters.
	guidCacheByteSize      = 1024*4 - 8 // 4088 bytes; with 8-byte offset, fits in a single 4096-byte size class on 64-bit.
	maxBytesToFillViaCache = 512        // Larger reads bypass the cache and go straight to crypto/rand.
)

const base64UrlAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// Compile-time invariants.
var (
	_ [0]struct{} = [guidCacheByteSize - 4088]struct{}{}
	_ [0]struct{} = [maxBytesToFillViaCache - 512]struct{}{}
	_ [guidCacheByteSize - maxBytesToFillViaCache]struct{}
	_ [GuidByteSize]byte = uuid.UUID{} // Verifies uuid.UUID has exact underlying type [16]byte.
)

//==============================================
// Errors and Variables
//==============================================

// Reader is a global, shared random byte reader backed by a per-P sync.Pool buffer filled from crypto/rand.
// It is safe for concurrent use.
var Reader io.Reader = reader{}

type staticError string

func (err staticError) Error() string { return string(err) } // err is already a string

const (
	// ErrInvalidBase64UrlGuidEncoding is returned when a Base64Url string does not represent a valid canonical Guid.
	ErrInvalidBase64UrlGuidEncoding = staticError("invalid Base64Url Guid encoding (invalid characters, non-zero padding bits, or length != 22)")

	// ErrInvalidGuidSlice is returned when a byte slice has an invalid length for a Guid.
	ErrInvalidGuidSlice = staticError("invalid Guid slice (length != 16 bytes)")

	// ErrBufferTooSmallBase64Url is returned when a destination slice is too small to receive a Base64Url-encoded Guid.
	ErrBufferTooSmallBase64Url = staticError("buffer is too small (length < 22 bytes)")
	errInvalidJSONGuid         = staticError("guid: cannot unmarshal JSON value into a Guid")
)

//==============================================
// Compile-time interface assertions
//==============================================

var (
	_ fmt.Stringer               = Guid{}
	_ encoding.TextMarshaler     = Guid{}
	_ encoding.TextUnmarshaler   = &Guid{}
	_ encoding.TextAppender      = Guid{}
	_ encoding.BinaryMarshaler   = Guid{}
	_ encoding.BinaryUnmarshaler = &Guid{}
	_ encoding.BinaryAppender    = Guid{}
	_ json.Marshaler             = Guid{}
	_ json.Unmarshaler           = &Guid{}
	_ io.Reader                  = reader{}
)

//==============================================
// Types
//==============================================

// Guid is a 16-byte (128-bit) random value.
type Guid struct {
	UUID uuid.UUID
}

// GuidPG is a 16-byte (128-bit) PostgreSQL sortable Guid formed as
// [8-byte big-endian Unix nanosecond timestamp][8 random bytes].
// It is optimized for PostgreSQL B-tree index keys.
type GuidPG struct {
	Guid // embedded
}

// GuidSS is a 16-byte (128-bit) SQL Server sortable Guid formed as
// [8 random bytes][8 bytes of SQL Server ordered Unix nanosecond timestamp].
// It is optimized for SQL Server clustered keys.
type GuidSS struct {
	Guid // embedded
}

type reader struct{} // implements io.Reader interface

//==============================================
// Private Types & Cache
//==============================================

// guidCache holds a 4088-byte buffer and byte offset (4096 bytes total on 64-bit).
type guidCache struct {
	buffer [guidCacheByteSize]byte
	offset int
}

// refill repopulates the entire cache buffer from crypto/rand.
// Marked noinline to keep the refill out of the hot-path I-cache.
//
//go:noinline
func (c *guidCache) refill() {
	cryptoRand.Read(c.buffer[:])
}

var guidCachePool = sync.Pool{
	New: func() any {
		return &guidCache{offset: guidCacheByteSize}
	},
}

// randUint64 draws 8 random bytes from guidCachePool.
func randUint64() uint64 {
	ci := guidCachePool.Get()
	c := ci.(*guidCache)

	offset := c.offset
	if uint(offset) > guidCacheByteSize-8 {
		c.refill()
		offset = 0
	}

	v := binary.LittleEndian.Uint64(c.buffer[offset : offset+8])
	//clear(c.buffer[offset : offset+8])
	c.offset = offset + 8

	guidCachePool.Put(ci)
	return v
}

//==============================================
// Guid Methods
//==============================================

// Compare compares g with other in big-endian byte order.
// Returns -1 if g < other, 0 if g == other, and +1 if g > other.
func (g Guid) Compare(other Guid) int {
	if c := cmp.Compare(binary.BigEndian.Uint64(g.UUID[:8]), binary.BigEndian.Uint64(other.UUID[:8])); c != 0 {
		return c
	}
	return cmp.Compare(binary.BigEndian.Uint64(g.UUID[8:]), binary.BigEndian.Uint64(other.UUID[8:]))
}

// MarshalBinary implements encoding.BinaryMarshaler.
func (g Guid) MarshalBinary() ([]byte, error) {
	return g.UUID[:], nil // Value receiver creates an independent copy safe to slice.
}

// AppendBinary implements encoding.BinaryAppender.
func (g Guid) AppendBinary(b []byte) ([]byte, error) {
	return append(b, g.UUID[:]...), nil
}

// UnmarshalBinary implements encoding.BinaryUnmarshaler.
// Requires data to be exactly 16 bytes.
func (g *Guid) UnmarshalBinary(data []byte) error {
	if len(data) != GuidByteSize {
		return ErrInvalidGuidSlice
	}
	copy(g.UUID[:], data)
	return nil
}

// MarshalText implements encoding.TextMarshaler.
func (g Guid) MarshalText() ([]byte, error) {
	buf := make([]byte, GuidBase64UrlByteSize)
	g.encodeBase64URL(buf)
	return buf, nil
}

// AppendText implements encoding.TextAppender.
func (g Guid) AppendText(b []byte) ([]byte, error) {
	n := len(b)
	b = slices.Grow(b, GuidBase64UrlByteSize)[:n+GuidBase64UrlByteSize]
	g.encodeBase64URL(b[n:])
	return b, nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
// Requires data to be exactly 22 valid canonical Base64Url bytes.
// Leaves g unmodified on error.
func (g *Guid) UnmarshalText(data []byte) error {
	if len(data) != GuidBase64UrlByteSize || !DecodeBase64URL(g.UUID[:], data) {
		return ErrInvalidBase64UrlGuidEncoding
	}
	return nil
}

// MarshalJSON implements json.Marshaler, encoding g as a Base64Url JSON string.
func (g Guid) MarshalJSON() ([]byte, error) {
	buf := make([]byte, GuidBase64UrlByteSize+2)
	buf[GuidBase64UrlByteSize+1], buf[0] = '"', '"'
	g.encodeBase64URL(buf[1 : 1+GuidBase64UrlByteSize])
	return buf, nil
}

// UnmarshalJSON implements json.Unmarshaler.
// Unmarshaling JSON null sets *g to the zero Guid. Leaves g unmodified on error.
func (g *Guid) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*g = Guid{}
		return nil
	}

	if len(data) != GuidBase64UrlByteSize+2 ||
		data[0] != '"' ||
		data[GuidBase64UrlByteSize+1] != '"' ||
		!DecodeBase64URL(g.UUID[:], data[1:1+GuidBase64UrlByteSize]) {
		return errInvalidJSONGuid
	}
	return nil
}

// String returns the canonical 22-character Base64Url string representation of g.
func (g Guid) String() string {
	buf := make([]byte, GuidBase64UrlByteSize)
	g.encodeBase64URL(buf)
	// Safe: buf is a fresh heap allocation that is never mutated or referenced after return.
	return unsafe.String(&buf[0], GuidBase64UrlByteSize)
}

// EncodeBase64URL encodes g into dst as a 22-byte Base64Url sequence.
func (g Guid) EncodeBase64URL(dst []byte) error {
	if len(dst) < GuidBase64UrlByteSize {
		return ErrBufferTooSmallBase64Url
	}
	g.encodeBase64URL(dst)
	return nil
}

// encode4 packs the top 24 bits of val (bits 31..8) into 4 Base64Url ASCII bytes
// laid out in little-endian order for direct PutUint32/PutUint64 writes.
func encode4(val uint32) uint32 {
	c0 := uint32(base64UrlAlphabet[val>>26])
	c1 := uint32(base64UrlAlphabet[(val>>20)&0x3F])
	c2 := uint32(base64UrlAlphabet[(val>>14)&0x3F])
	c3 := uint32(base64UrlAlphabet[(val>>8)&0x3F])
	return c0 | (c1 << 8) | (c2 << 16) | (c3 << 24)
}

// encodeBase64URL encodes g into dst[:22]. Caller must ensure len(dst) >= 22.
func (g *Guid) encodeBase64URL(dst []byte) {
	_ = dst[GuidBase64UrlByteSize-1] // BCE for all dst writes

	hi := binary.BigEndian.Uint64(g.UUID[0:8])
	lo := binary.BigEndian.Uint64(g.UUID[8:16])

	// Bytes 0..5 -> chars 0..7
	w0 := uint64(encode4(uint32(hi>>32))) | (uint64(encode4(uint32(hi>>8))) << 32)
	binary.LittleEndian.PutUint64(dst[0:8], w0)

	// Bytes 6..11 -> chars 8..15
	w1 := uint64(encode4(uint32(hi)<<16|uint32(lo>>48))) | (uint64(encode4(uint32(lo>>24))) << 32)
	binary.LittleEndian.PutUint64(dst[8:16], w1)

	// Bytes 12..14 -> chars 16..19
	binary.LittleEndian.PutUint32(dst[16:20], encode4(uint32(lo)))

	// Byte 15 -> chars 20..21
	b15 := byte(lo)
	w2 := uint16(base64UrlAlphabet[b15>>2]) | (uint16(base64UrlAlphabet[(b15&0x03)<<4]) << 8)
	binary.LittleEndian.PutUint16(dst[20:22], w2)
}

//==============================================
// reader Methods
//==============================================

// Read fills b with random bytes sourced from crypto/rand via a per-P sync.Pool cache.
// For len(b) > 512, Read delegates directly to crypto/rand.Read.
// Performance is Nx faster than crypto/rand.Read for small slices.
func (r reader) Read(b []byte) (int, error) {
	n := len(b)
	if n == 0 {
		return 0, nil
	}
	if n > maxBytesToFillViaCache {
		return cryptoRand.Read(b)
	}

	ci := guidCachePool.Get()
	c := ci.(*guidCache)

	offset := c.offset
	if uint(offset) > uint(guidCacheByteSize-n) {
		c.refill()
		offset = 0
	}

	copy(b, c.buffer[offset:offset+n])
	//clear(c.buffer[offset : offset+n])
	c.offset = offset + n

	guidCachePool.Put(ci)
	return n, nil
}

//==============================================
// GuidPG Methods
//==============================================

// Timestamp extracts the UTC creation timestamp from the first 8 bytes (Unix nanoseconds).
func (g GuidPG) Timestamp() time.Time {
	ts := int64(binary.BigEndian.Uint64(g.UUID[0:8]))
	return time.Unix(0, ts).UTC()
}

// Compare compares g with other in big-endian byte order (matching PostgreSQL uuid).
func (g GuidPG) Compare(other GuidPG) int {
	return g.Guid.Compare(other.Guid)
}

//==============================================
// GuidSS Methods
//==============================================

// Timestamp extracts the UTC creation timestamp from the last 8 bytes (SQL Server byte order).
func (g GuidSS) Timestamp() time.Time {
	encoded := binary.BigEndian.Uint64(g.UUID[8:16])
	ts := int64(bits.RotateLeft64(encoded, 16))
	return time.Unix(0, ts).UTC()
}

// Compare compares g with other using SQL Server's uniqueidentifier ordering rules
// (raw SQL Server bytes in order: 10, 11, 12, 13, 14, 15, 8, 9, 6, 7, 4, 5, 0, 1, 2, 3).
func (g GuidSS) Compare(other GuidSS) int {
	// High 64 bits: bytes [10, 11, 12, 13, 14, 15, 8, 9] (identical in RFC and SQL Server layouts).
	gHi := bits.RotateLeft64(binary.BigEndian.Uint64(g.UUID[8:16]), 16)
	oHi := bits.RotateLeft64(binary.BigEndian.Uint64(other.UUID[8:16]), 16)
	if c := cmp.Compare(gHi, oHi); c != 0 {
		return c
	}

	// Low 64 bits: g.UUID[0:8] is RFC big-endian, where fields [0..3], [4..5], [6..7] are
	// byte-reversed relative to SQL Server's raw little-endian bytes src[0..7]. Reading
	// g.UUID[0:8] as a little-endian uint64 yields MSB->LSB order:
	// [g.UUID[7], g.UUID[6], g.UUID[5], g.UUID[4], g.UUID[3], g.UUID[2], g.UUID[1], g.UUID[0]]
	// == [src[6], src[7], src[4], src[5], src[0], src[1], src[2], src[3]].
	gLo := binary.LittleEndian.Uint64(g.UUID[0:8])
	oLo := binary.LittleEndian.Uint64(other.UUID[0:8])
	return cmp.Compare(gLo, oLo)
}

// LoadFromSQLServerBytes loads a GuidSS from a 16-byte slice in SQL Server mixed-endian byte order.
func (g *GuidSS) LoadFromSQLServerBytes(src []byte) error {
	if len(src) != GuidByteSize {
		return ErrInvalidGuidSlice
	}
	_ = src[GuidByteSize-1] // BCE

	g.UUID = [GuidByteSize]byte{
		src[3], src[2], src[1], src[0], // Swap bytes 0-3
		src[5], src[4], // Swap bytes 4-5
		src[7], src[6], // Swap bytes 6-7
		src[8], src[9], src[10], src[11], src[12], src[13], src[14], src[15], // Bytes 8-15 remain in order
	}
	return nil
}

// SQLServerBytes returns the 16-byte representation of g in SQL Server mixed-endian byte order.
func (g GuidSS) SQLServerBytes() [GuidByteSize]byte {
	u := g.UUID
	return [GuidByteSize]byte{
		u[3], u[2], u[1], u[0], // Swap bytes 0-3
		u[5], u[4],
		u[7], u[6],
		u[8], u[9], u[10], u[11], u[12], u[13], u[14], u[15],
	}
}

//==============================================
// Standalone Functions
//==============================================

// Nil returns the nil Guid (all 128 bits zero).
func Nil() Guid { return Guid{} }

// Max returns the maximum Guid (all 128 bits one).
func Max() Guid {
	return Guid{UUID: [GuidByteSize]byte{
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	}}
}

// New generates a new 128-bit random Guid.
func New() (g Guid) {
	ci := guidCachePool.Get()
	c := ci.(*guidCache)

	offset := c.offset
	if uint(offset) > guidCacheByteSize-GuidByteSize {
		c.refill()
		offset = 0
	}

	copy(g.UUID[:], c.buffer[offset:offset+GuidByteSize])
	//clear(c.buffer[offset : offset+GuidByteSize])
	c.offset = offset + GuidByteSize

	guidCachePool.Put(ci)
	return g
}

// NewPG generates a new PostgreSQL sortable Guid as [8-byte UnixNano timestamp][8 random bytes].
func NewPG() GuidPG {
	return newPG(time.Now().UnixNano())
}

func newPG(ts int64) (g GuidPG) {
	binary.BigEndian.PutUint64(g.UUID[0:8], uint64(ts))
	binary.LittleEndian.PutUint64(g.UUID[8:16], randUint64())
	return g
}

// NewSS generates a new SQL Server sortable Guid as [8 random bytes][8-byte SQL Server ordered UnixNano timestamp].
func NewSS() GuidSS {
	return newSS(time.Now().UnixNano())
}

func newSS(ts int64) (g GuidSS) {
	binary.LittleEndian.PutUint64(g.UUID[0:8], randUint64())
	binary.BigEndian.PutUint64(g.UUID[8:16], bits.RotateLeft64(uint64(ts), -16))
	return g
}

// NewString generates a new random Guid and returns its canonical Base64Url string.
func NewString() string {
	return New().String()
}

// Parse parses a 22-character canonical Base64Url string into a Guid.
func Parse(s string) (g Guid, err error) {
	if len(s) != GuidBase64UrlByteSize {
		return Guid{}, ErrInvalidBase64UrlGuidEncoding
	}
	// Safe: DecodeBase64URL only reads sBytes and never mutates or retains it.
	sBytes := unsafe.Slice(unsafe.StringData(s), GuidBase64UrlByteSize)
	if !DecodeBase64URL(g.UUID[:], sBytes) {
		return Guid{}, ErrInvalidBase64UrlGuidEncoding
	}
	return g, nil
}

// MustParse calls Parse(s) and panics if it returns an error.
func MustParse(s string) Guid {
	g, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return g
}

// ParseBytes parses a 22-byte canonical Base64Url slice into a Guid.
func ParseBytes(src []byte) (g Guid, err error) {
	if len(src) != GuidBase64UrlByteSize || !DecodeBase64URL(g.UUID[:], src) {
		return Guid{}, ErrInvalidBase64UrlGuidEncoding
	}
	return g, nil
}

// FromBytes returns a Guid from the first 16 bytes of src.
// Excess bytes beyond 16 are ignored; returns ErrInvalidGuidSlice if len(src) < 16.
func FromBytes(src []byte) (Guid, error) {
	if len(src) < GuidByteSize {
		return Guid{}, ErrInvalidGuidSlice
	}
	var g Guid
	copy(g.UUID[:], src)
	return g, nil
}

// DecodeBase64URL decodes the first 22 bytes of src as canonical Base64Url into dst[:16].
// Returns false without modifying dst if len(dst) < 16, len(src) < 22, any character is
// outside the Base64Url alphabet, or the 4 trailing padding bits are non-zero.
func DecodeBase64URL(dst []byte, src []byte) bool {
	if len(dst) < GuidByteSize || len(src) < GuidBase64UrlByteSize {
		return false
	}

	_ = dst[GuidByteSize-1]
	_ = src[GuidBase64UrlByteSize-1]

	b0 := decodeLookup[src[0]]
	b1 := decodeLookup[src[1]]
	b2 := decodeLookup[src[2]]
	b3 := decodeLookup[src[3]]
	invalid := b0 | b1 | b2 | b3
	hi := (uint64(b0) << 58) | (uint64(b1) << 52) | (uint64(b2) << 46) | (uint64(b3) << 40)

	b4 := decodeLookup[src[4]]
	b5 := decodeLookup[src[5]]
	b6 := decodeLookup[src[6]]
	b7 := decodeLookup[src[7]]
	invalid |= b4 | b5 | b6 | b7
	hi |= (uint64(b4) << 34) | (uint64(b5) << 28) | (uint64(b6) << 22) | (uint64(b7) << 16)

	b8 := decodeLookup[src[8]]
	b9 := decodeLookup[src[9]]
	b10 := decodeLookup[src[10]]
	b11 := decodeLookup[src[11]]
	invalid |= b8 | b9 | b10 | b11
	hi |= (uint64(b8) << 10) | (uint64(b9) << 4) | (uint64(b10) >> 2)
	lo := (uint64(b10) << 62) | (uint64(b11) << 56)

	b12 := decodeLookup[src[12]]
	b13 := decodeLookup[src[13]]
	b14 := decodeLookup[src[14]]
	b15 := decodeLookup[src[15]]
	invalid |= b12 | b13 | b14 | b15
	lo |= (uint64(b12) << 50) | (uint64(b13) << 44) | (uint64(b14) << 38) | (uint64(b15) << 32)

	b16 := decodeLookup[src[16]]
	b17 := decodeLookup[src[17]]
	b18 := decodeLookup[src[18]]
	b19 := decodeLookup[src[19]]
	invalid |= b16 | b17 | b18 | b19
	lo |= (uint64(b16) << 26) | (uint64(b17) << 20) | (uint64(b18) << 14) | (uint64(b19) << 8)

	b20 := decodeLookup[src[20]]
	b21 := decodeLookup[src[21]]
	invalid |= b20 | b21
	lo |= (uint64(b20) << 2) | (uint64(b21) >> 4)

	// Reject any invalid character (value 0xFF) or non-zero trailing 4 padding bits.
	if invalid >= 64 || b21&0x0F != 0 {
		return false
	}

	binary.BigEndian.PutUint64(dst[0:8], hi)
	binary.BigEndian.PutUint64(dst[8:16], lo)
	return true
}

// Read fills b with random bytes from Reader.
// With the default Reader, it never returns an error and always fills b entirely.
func Read(b []byte) (int, error) {
	if r, ok := Reader.(reader); ok {
		return r.Read(b)
	}
	return io.ReadFull(Reader, b)
}

//==============================================
// Lookup Tables
//==============================================

// decodeLookup maps ASCII byte values to 6-bit Base64Url values (0..63), or 0xFF if invalid.
var decodeLookup = [256]byte{
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x3E, 0xFF, 0xFF,
	0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3A, 0x3B,
	0x3C, 0x3D, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06,
	0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x0E,
	0x0F, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16,
	0x17, 0x18, 0x19, 0xFF, 0xFF, 0xFF, 0xFF, 0x3F,
	0xFF, 0x1A, 0x1B, 0x1C, 0x1D, 0x1E, 0x1F, 0x20,
	0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28,
	0x29, 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x2F, 0x30,
	0x31, 0x32, 0x33, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
}

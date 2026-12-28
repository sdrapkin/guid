//go:build go1.27

package guid

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"
)

//*******************
// Helpful commands:
//
// go test -race -v -coverprofile="coverage.txt"
// go tool cover -func="coverage.txt"
// go tool cover -html="coverage.txt"
// go test -fuzz=^FuzzParse$ -fuzztime=10s
// go test -bench=".*" -benchmem -benchtime=4s
//*******************

// testcases is shared with guid_benchmarks_test.go (expects 20 entries).
var testcases = []struct {
	guidAsHex string
	base64Url string
}{
	{"00000000000000000000000000000000", "AAAAAAAAAAAAAAAAAAAAAA"},
	{"ffffffffffffffffffffffffffffffff", "_____________________w"},
	{"1234567890abcdef1234567890abcdef", "EjRWeJCrze8SNFZ4kKvN7w"},
	{"deadbeefdeadbeefdeadbeefdeadbeef", "3q2-796tvu_erb7v3q2-7w"},
	{"0102030405060708090a0b0c0d0e0f10", "AQIDBAUGBwgJCgsMDQ4PEA"},
	{"abcdefabcdefabcdefabcdefabcdefab", "q83vq83vq83vq83vq83vqw"},
	{"00112233445566778899aabbccddeeff", "ABEiM0RVZneImaq7zN3u_w"},
	{"112233445566778899aabbccddeeff00", "ESIzRFVmd4iZqrvM3e7_AA"},
	{"cafebabecafebabecafebabecafebabe", "yv66vsr-ur7K_rq-yv66vg"},
	{"0f1e2d3c4b5a69788796a5b4c3d2e1f0", "Dx4tPEtaaXiHlqW0w9Lh8A"},
	{"4B2201F58645249A4B73596A9FACBC30", "SyIB9YZFJJpLc1lqn6y8MA"},
	{"9F8FFDFF0E51C078BDA3F774A0674714", "n4_9_w5RwHi9o_d0oGdHFA"},
	{"2C1FBA58F91CDB55372BB51A55B6B3F2", "LB-6WPkc21U3K7UaVbaz8g"},
	{"77E555B922679136D944FADF705DEED5", "d-VVuSJnkTbZRPrfcF3u1Q"},
	{"95AFF5DE37A2CA5AD243DE05A4CDC948", "la_13jeiylrSQ94FpM3JSA"},
	{"F9BFE865B2AE755239C02648CB7A344B", "-b_oZbKudVI5wCZIy3o0Sw"},
	{"E9DF3B1BA91D4133C406C2EF9EB252C6", "6d87G6kdQTPEBsLvnrJSxg"},
	{"5FF246A5B6F629003BA2B4059CE0F77D", "X_JGpbb2KQA7orQFnOD3fQ"},
	{"2AB693B0F0AE0703C92F7E7C6FF3A2BA", "KraTsPCuBwPJL358b_Oiug"},
	{"8F29EAE3EF26F279E43AEAE0CD5EE306", "jynq4-8m8nnkOurgzV7jBg"},
}

var testUUID = MustParse("FBzYOSdp3VEBK7jzXPZleA")

func duplicatesFound(guids []Guid) bool {
	seen := make(map[Guid]struct{}, len(guids))
	for _, g := range guids {
		seen[g] = struct{}{}
	}
	return len(seen) != len(guids)
}

func TestGuidLength(t *testing.T) {
	if got := len(New().UUID); got != GuidByteSize {
		t.Errorf("Generated Guid length = %d, want %d", got, GuidByteSize)
	}
}

func TestGenerateGuids(t *testing.T) {
	guids := make([]Guid, 1_000_000)
	for i := range guids {
		guids[i] = New()
	}
	guids[len(guids)-1] = Nil()
	if duplicatesFound(guids) {
		t.Error("Duplicate Guids found")
	}
}

func TestGenerateGuidsInParallel(t *testing.T) {
	const total = 4_000_000
	guids := make([]Guid, total)
	numCPUs := runtime.NumCPU()
	chunkSize := total / numCPUs

	var wg sync.WaitGroup
	t.Logf("Using %d CPUs for parallel GUID generation", numCPUs)
	wg.Add(numCPUs)

	for i := range numCPUs {
		go func(workerID int) {
			defer wg.Done()
			start := workerID * chunkSize
			end := start + chunkSize
			if workerID == numCPUs-1 {
				end = total
			}
			for j := start; j < end; j++ {
				g := New()
				_ = g.String()
				guids[j] = g
			}
		}(i)
	}
	wg.Wait()

	guids[len(guids)-1] = Nil()
	if duplicatesFound(guids) {
		t.Error("Duplicate Guids found")
	}
}

func TestGuid_AppendText(t *testing.T) {
	g := New()

	t.Run("Append to nil slice", func(t *testing.T) {
		b, err := g.AppendText(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(b) != g.String() {
			t.Errorf("got %q, want %q", string(b), g.String())
		}
	})

	t.Run("Append to existing prefix", func(t *testing.T) {
		prefix := []byte("prefix-")
		b, err := g.AppendText(prefix)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "prefix-" + g.String()
		if string(b) != want {
			t.Errorf("got %q, want %q", string(b), want)
		}
	})

	t.Run("Append with pre-allocated capacity", func(t *testing.T) {
		buf := make([]byte, 0, 64)
		b, err := g.AppendText(buf)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(b) != g.String() {
			t.Errorf("got %q, want %q", string(b), g.String())
		}
	})
}

func TestGuid_AppendBinary(t *testing.T) {
	g := New()

	t.Run("Append to nil slice", func(t *testing.T) {
		b, err := g.AppendBinary(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !bytes.Equal(b, g.UUID[:]) {
			t.Errorf("got %x, want %x", b, g.UUID[:])
		}
	})

	t.Run("Append to existing prefix", func(t *testing.T) {
		prefix := []byte{0xDE, 0xAD}
		b, err := g.AppendBinary(prefix)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := append([]byte{0xDE, 0xAD}, g.UUID[:]...)
		if !bytes.Equal(b, want) {
			t.Errorf("got %x, want %x", b, want)
		}
	})

	t.Run("Append with pre-allocated capacity", func(t *testing.T) {
		buf := make([]byte, 0, 64)
		b, err := g.AppendBinary(buf)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !bytes.Equal(b, g.UUID[:]) {
			t.Errorf("got %x, want %x", b, g.UUID[:])
		}
	})
}

func TestValueReceivers(t *testing.T) {
	if str := New().String(); len(str) != GuidBase64UrlByteSize {
		t.Errorf("New().String() length = %d, want %d", len(str), GuidBase64UrlByteSize)
	}
	if NewPG().Timestamp().IsZero() {
		t.Error("NewPG().Timestamp() returned zero time")
	}
	if NewSS().Timestamp().IsZero() {
		t.Error("NewSS().Timestamp() returned zero time")
	}
	g := New()
	if formatted := fmt.Sprintf("%s", g); formatted != g.String() {
		t.Errorf("fmt.Sprintf(%%s, g) = %q, want %q", formatted, g.String())
	}
}

func TestGuid_ToBase64Url_RoundTrip(t *testing.T) {
	for _, tc := range testcases {
		raw, err := hex.DecodeString(tc.guidAsHex)
		if err != nil {
			t.Fatalf("Failed to decode hex string %q: %v", tc.guidAsHex, err)
		}
		if len(raw) != GuidByteSize {
			t.Fatalf("Decoded hex string %q to %d bytes, want %d", tc.guidAsHex, len(raw), GuidByteSize)
		}

		var g1 Guid
		copy(g1.UUID[:], raw)

		if got := g1.String(); got != tc.base64Url {
			t.Errorf("Guid %q: got Base64Url %q, want %q", tc.guidAsHex, got, tc.base64Url)
		}

		g2, err := Parse(tc.base64Url)
		if err != nil {
			t.Errorf("Parse(%q) failed: %v", tc.base64Url, err)
			continue
		}
		if g1 != g2 {
			t.Errorf("Round-trip mismatch: original %x, parsed %x", g1, g2)
		}
	}
}

func TestGuid_Marshaling_ZeroAndNilInputs(t *testing.T) {
	t.Run("UnmarshalBinary", func(t *testing.T) {
		errorCases := []struct {
			name  string
			input []byte
		}{
			{"nil input", nil},
			{"empty slice", []byte{}},
			{"short slice", []byte{1, 2, 3}},
			{"15 bytes", make([]byte, GuidByteSize-1)},
			{"17 bytes", make([]byte, GuidByteSize+1)},
			{"32 bytes", make([]byte, 32)},
		}

		for _, tc := range errorCases {
			t.Run(tc.name, func(t *testing.T) {
				g := testUUID
				if err := g.UnmarshalBinary(tc.input); !errors.Is(err, ErrInvalidGuidSlice) {
					t.Errorf("UnmarshalBinary(%d bytes) err = %v, want %v", len(tc.input), err, ErrInvalidGuidSlice)
				}
				if g != testUUID {
					t.Errorf("UnmarshalBinary mutated Guid on error: got %v, want %v", g, testUUID)
				}
			})
		}
	})

	t.Run("MarshalBinary", func(t *testing.T) {
		g := New()
		marshaled, err := g.MarshalBinary()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(marshaled) != GuidByteSize {
			t.Errorf("got %d bytes, want %d", len(marshaled), GuidByteSize)
		}
		if !bytes.Equal(g.UUID[:], marshaled) {
			t.Error("marshaled slice does not match original Guid")
		}
		g.UUID[0] ^= 0x01
		if bytes.Equal(g.UUID[:], marshaled) {
			t.Error("mutating original Guid affected marshaled slice")
		}
	})

	t.Run("UnmarshalText", func(t *testing.T) {
		errorCases := []struct {
			name  string
			input []byte
		}{
			{"nil input", nil},
			{"empty slice", []byte{}},
			{"short input", []byte("short")},
			{"invalid chars", []byte("!@#$%^&*()_+{}|")},
			{"valid prefix with trailing garbage", []byte("AAAAAAAAAAAAAAAAAAAAAAextra")},
			{"valid prefix with 1 extra char", []byte("AAAAAAAAAAAAAAAAAAAAAAA")},
			{"padded base64url", []byte("AAAAAAAAAAAAAAAAAAAAAA==")},
			{"non-zero final padding bits", []byte("AAAAAAAAAAAAAAAAAAAAAB")},
			{"invalid final chars", []byte("AAAAAAAAAAAAAAAAAAAA!!")},
		}

		for _, tc := range errorCases {
			t.Run(tc.name, func(t *testing.T) {
				g := testUUID
				if err := g.UnmarshalText(tc.input); !errors.Is(err, ErrInvalidBase64UrlGuidEncoding) {
					t.Errorf("UnmarshalText(%q) err = %v, want %v", tc.input, err, ErrInvalidBase64UrlGuidEncoding)
				}
				if g != testUUID {
					t.Errorf("UnmarshalText mutated Guid on error: got %v, want %v", g, testUUID)
				}
			})
		}
	})

	t.Run("MarshalText", func(t *testing.T) {
		var g Guid
		txt, err := g.MarshalText()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(txt) != GuidBase64UrlByteSize {
			t.Errorf("got %d bytes, want %d", len(txt), GuidBase64UrlByteSize)
		}
	})
}

func TestGuid_Parse_and_ParseBytes(t *testing.T) {
	t.Run("Parse", func(t *testing.T) {
		for _, in := range []string{"", "short", "AAAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAA=="} {
			if _, err := Parse(in); !errors.Is(err, ErrInvalidBase64UrlGuidEncoding) {
				t.Errorf("Parse(%q) err = %v, want %v", in, err, ErrInvalidBase64UrlGuidEncoding)
			}
		}
	})

	t.Run("ParseBytes", func(t *testing.T) {
		for _, in := range [][]byte{nil, {}, []byte("short"), []byte("AAAAAAAAAAAAAAAAAAAAAAA")} {
			if _, err := ParseBytes(in); !errors.Is(err, ErrInvalidBase64UrlGuidEncoding) {
				t.Errorf("ParseBytes(%q) err = %v, want %v", in, err, ErrInvalidBase64UrlGuidEncoding)
			}
		}
	})
}

func TestGuidStringEqualMarshalText(t *testing.T) {
	for range 10_000 {
		g := New()
		s := g.String()
		txt, err := g.MarshalText()
		if err != nil {
			t.Fatalf("MarshalText failed: %v", err)
		}
		if s != string(txt) {
			t.Errorf("String() != MarshalText(): %q vs %q", s, string(txt))
		}
	}
}

func TestParseAndDecodeBase64URL(t *testing.T) {
	for _, tc := range testcases {
		g1, err := Parse(tc.base64Url)
		if err != nil {
			t.Errorf("Parse(%q) failed: %v", tc.base64Url, err)
			continue
		}

		var g2 Guid
		if !DecodeBase64URL(g2.UUID[:], []byte(tc.base64Url)) {
			t.Errorf("DecodeBase64URL(%q) failed", tc.base64Url)
		}
		if g2 != g1 {
			t.Errorf("DecodeBase64URL(%q) = %x, want %x", tc.base64Url, g2, g1)
		}
	}

	// Undersized output slice must fail without modifying dst.
	var undersizedDst [GuidByteSize - 1]byte
	for i := range undersizedDst {
		undersizedDst[i] = 0xAA
	}
	wantUndersized := undersizedDst
	if DecodeBase64URL(undersizedDst[:], []byte("AAAAAAAAAAAAAAAAAAAAAA")) {
		t.Error("DecodeBase64URL should fail when dst slice is under 16 bytes")
	}
	if undersizedDst != wantUndersized {
		t.Error("DecodeBase64URL modified undersized dst on error")
	}

	// Invalid inputs must fail without modifying dst.
	unicodeStr := "こんaにちは世ち"
	if len(unicodeStr) != GuidBase64UrlByteSize {
		t.Fatalf("Unicode test setup failure: expected %d bytes, got %d", GuidBase64UrlByteSize, len(unicodeStr))
	}

	invalidInputs := []string{
		"",
		"short",
		"!@#$%^&*()_+{}|",
		"!AAAAAAAAAAAAAAAAAAAAA", // invalid at index 0
		"AAAAAAAAAA!AAAAAAAAAAA", // invalid at index 10
		"AAAAAAAAAAAAAAAAAAAA!A", // invalid at index 20
		"AAAAAAAAAAAAAAAAAAAAA!", // invalid at index 21
		"AAAAAAAAAAAAAAAAAAAAAB", // non-zero trailing padding bits
		unicodeStr,
	}

	for _, in := range invalidInputs {
		g := testUUID
		if DecodeBase64URL(g.UUID[:], []byte(in)) {
			t.Errorf("DecodeBase64URL(%q) should fail", in)
		}
		if g != testUUID {
			t.Errorf("DecodeBase64URL(%q) mutated dst on failure: got %x, want %x", in, g.UUID, testUUID.UUID)
		}
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) should fail", in)
		}
	}
}

func TestDecodeBase64URL_ValidFinalSextets(t *testing.T) {
	tests := []struct {
		finalChar byte
		lastByte  byte
	}{
		{'A', 0},
		{'Q', 1},
		{'g', 2},
		{'w', 3},
	}

	for _, test := range tests {
		t.Run(string(test.finalChar), func(t *testing.T) {
			src := []byte("AAAAAAAAAAAAAAAAAAAAAA")
			src[GuidBase64UrlByteSize-1] = test.finalChar

			var g Guid
			if !DecodeBase64URL(g.UUID[:], src) {
				t.Fatalf("DecodeBase64URL(%q) failed", src)
			}
			if g.UUID[GuidByteSize-1] != test.lastByte {
				t.Errorf("last byte = %d, want %d", g.UUID[GuidByteSize-1], test.lastByte)
			}
		})
	}
}

func TestMax(t *testing.T) {
	var gmax Guid
	for i := range len(gmax.UUID) {
		gmax.UUID[i] = 0xFF
	}
	if gmax != Max() {
		t.Errorf("Max() = %x, want %x", Max(), gmax)
	}
}

func TestNilGuidBehavior(t *testing.T) {
	var nilGuid Guid
	if nilGuid != Nil() {
		t.Errorf("Zero Guid should equal Nil(), got %v", nilGuid)
	}
	if Nil().String() != "AAAAAAAAAAAAAAAAAAAAAA" {
		t.Errorf("Nil().String() = %q, want %q", Nil().String(), "AAAAAAAAAAAAAAAAAAAAAA")
	}
	txt, err := Nil().MarshalText()
	if err != nil {
		t.Errorf("Nil().MarshalText() error: %v", err)
	}
	if string(txt) != "AAAAAAAAAAAAAAAAAAAAAA" {
		t.Errorf("Nil().MarshalText() = %q, want %q", string(txt), "AAAAAAAAAAAAAAAAAAAAAA")
	}
	bin, err := Nil().MarshalBinary()
	if err != nil {
		t.Errorf("Nil().MarshalBinary() error: %v", err)
	}
	if len(bin) != GuidByteSize {
		t.Errorf("Nil().MarshalBinary() returned %d bytes, want %d", len(bin), GuidByteSize)
	}
}

func TestGuidEquality(t *testing.T) {
	g1 := New()
	g2 := g1
	if g1 != g2 {
		t.Error("Copied Guid should be equal to original")
	}
	g3 := New()
	if g1 == g3 {
		t.Error("Different Guids should not be equal")
	}
}

func TestGuidMarshalUnmarshalRoundTrip(t *testing.T) {
	g := New()

	bin, err := g.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary failed: %v", err)
	}
	var g2 Guid
	if err := g2.UnmarshalBinary(bin); err != nil {
		t.Fatalf("UnmarshalBinary failed: %v", err)
	}
	if g != g2 {
		t.Error("MarshalBinary/UnmarshalBinary round-trip mismatch")
	}

	txt, err := g.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText failed: %v", err)
	}
	var g3 Guid
	if err := g3.UnmarshalText(txt); err != nil {
		t.Fatalf("UnmarshalText failed: %v", err)
	}
	if g != g3 {
		t.Error("MarshalText/UnmarshalText round-trip mismatch")
	}
}

func TestGuidStringLengthAndUniqueness(t *testing.T) {
	seen := make(map[string]struct{}, 1000)
	for range 1000 {
		s := New().String()
		if len(s) != GuidBase64UrlByteSize {
			t.Errorf("Guid.String() length = %d, want %d", len(s), GuidBase64UrlByteSize)
		}
		if _, exists := seen[s]; exists {
			t.Errorf("Duplicate Guid string: %q", s)
		}
		seen[s] = struct{}{}
	}
}

func TestGuidEncodeBase64URLBufferSizes(t *testing.T) {
	g := New()

	if err := g.EncodeBase64URL(nil); !errors.Is(err, ErrBufferTooSmallBase64Url) {
		t.Errorf("EncodeBase64URL(nil) err = %v, want %v", err, ErrBufferTooSmallBase64Url)
	}

	for bufLen := range GuidBase64UrlByteSize {
		buf := make([]byte, bufLen)
		if err := g.EncodeBase64URL(buf); !errors.Is(err, ErrBufferTooSmallBase64Url) {
			t.Errorf("EncodeBase64URL(len=%d) err = %v, want %v", bufLen, err, ErrBufferTooSmallBase64Url)
		}
	}

	want := g.String()
	for bufLen := GuidBase64UrlByteSize; bufLen < GuidBase64UrlByteSize*4; bufLen++ {
		buf := make([]byte, bufLen)
		if err := g.EncodeBase64URL(buf); err != nil {
			t.Errorf("EncodeBase64URL(len=%d) returned unexpected error: %v", bufLen, err)
		}
		if string(buf[:GuidBase64UrlByteSize]) != want {
			t.Errorf("EncodeBase64URL(len=%d) = %q, want %q", bufLen, buf[:GuidBase64UrlByteSize], want)
		}
	}
}

func TestGuidJSONMarshaling(t *testing.T) {
	type guidContainer struct {
		ID Guid `json:"id"`
	}
	type nullableGuidContainer struct {
		ID *Guid `json:"id"`
	}

	newGuidPtr := func() *Guid {
		g := New()
		return &g
	}

	nilGuid := Nil()
	nilGuidPtr := &nilGuid

	cases := []struct {
		name         string
		input        any
		expectedJSON string
		getClone     func() any
		isEqual      func(original, clone any) bool
	}{
		{
			name:     "Wrapper with non-nil Guid",
			input:    guidContainer{ID: New()},
			getClone: func() any { return &guidContainer{} },
			isEqual: func(original, clone any) bool {
				return original.(guidContainer).ID == clone.(*guidContainer).ID
			},
		},
		{
			name:     "Wrapper with nil Guid",
			input:    guidContainer{ID: Nil()},
			getClone: func() any { return &guidContainer{} },
			isEqual: func(original, clone any) bool {
				return original.(guidContainer).ID == clone.(*guidContainer).ID
			},
		},
		{
			name:         "Wrapper with nil pointer to Guid",
			input:        nullableGuidContainer{ID: nil},
			expectedJSON: `{"id":null}`,
			getClone:     func() any { return &nullableGuidContainer{ID: newGuidPtr()} },
			isEqual: func(original, clone any) bool {
				return original.(nullableGuidContainer).ID == clone.(*nullableGuidContainer).ID
			},
		},
		{
			name:         "Wrapper with pointer to nil Guid",
			input:        nullableGuidContainer{ID: nilGuidPtr},
			expectedJSON: `{"id":"AAAAAAAAAAAAAAAAAAAAAA"}`,
			getClone:     func() any { return &nullableGuidContainer{ID: newGuidPtr()} },
			isEqual: func(original, clone any) bool {
				return *original.(nullableGuidContainer).ID == *clone.(*nullableGuidContainer).ID
			},
		},
		{
			name:     "Wrapper with pointer to non-nil Guid",
			input:    nullableGuidContainer{ID: newGuidPtr()},
			getClone: func() any { return &nullableGuidContainer{} },
			isEqual: func(original, clone any) bool {
				return *original.(nullableGuidContainer).ID == *clone.(*nullableGuidContainer).ID
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.input)
			if err != nil {
				t.Fatalf("json.Marshal failed: %v", err)
			}
			if tc.expectedJSON != "" && string(data) != tc.expectedJSON {
				t.Fatalf("json.Marshal got %s, want %s", string(data), tc.expectedJSON)
			}
			clone := tc.getClone()
			if err := json.Unmarshal(data, clone); err != nil {
				t.Fatalf("json.Unmarshal failed: %v", err)
			}
			if !tc.isEqual(tc.input, clone) {
				t.Errorf("JSON round-trip mismatch: got %+v, want %+v", clone, tc.input)
			}
		})
	}
}

func TestJSON(t *testing.T) {
	type S struct {
		ID1 Guid
		ID2 Guid
	}
	s1 := S{ID1: testUUID}
	data, err := json.Marshal(&s1)
	if err != nil {
		t.Fatal(err)
	}
	var s2 S
	if err := json.Unmarshal(data, &s2); err != nil {
		t.Fatal(err)
	}
	if s1 != s2 {
		t.Errorf("got %#v, want %#v", s2, s1)
	}
}

func TestUnmarshalJSON(t *testing.T) {
	type S struct {
		ID1 Guid
		ID2 Guid `json:"ID2,omitempty"`
	}

	cases := map[string]struct {
		data           []byte
		initial        Guid
		expectedError  bool
		expectedResult Guid
	}{
		"success": {
			data:           []byte(`{"ID1": "FBzYOSdp3VEBK7jzXPZleA"}`),
			expectedError:  false,
			expectedResult: testUUID,
		},
		"zero": {
			data:           []byte(`{"ID1": "AAAAAAAAAAAAAAAAAAAAAA"}`),
			initial:        testUUID,
			expectedError:  false,
			expectedResult: Nil(),
		},
		"null zeroes existing Guid": {
			data:           []byte(`{"ID1": null}`),
			initial:        testUUID,
			expectedError:  false,
			expectedResult: Nil(),
		},
		"empty string fails without mutating": {
			data:           []byte(`{"ID1": ""}`),
			initial:        testUUID,
			expectedError:  true,
			expectedResult: testUUID,
		},
		"omitempty empty string fails": {
			data:           []byte(`{"ID2": ""}`),
			expectedError:  true,
			expectedResult: Nil(),
		},
		"reject unquoted number": {
			data:           []byte(`{"ID1": 1234567890123456789012}`),
			initial:        testUUID,
			expectedError:  true,
			expectedResult: testUUID,
		},
		"reject non-canonical padding bits": {
			data:           []byte(`{"ID1": "AAAAAAAAAAAAAAAAAAAAAB"}`),
			initial:        testUUID,
			expectedError:  true,
			expectedResult: testUUID,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := S{ID1: tc.initial}
			err := json.Unmarshal(tc.data, &s)
			if (err != nil) != tc.expectedError {
				t.Errorf("json.Unmarshal(%s) err = %v, expectedError = %v", tc.data, err, tc.expectedError)
			}
			if s.ID1 != tc.expectedResult {
				t.Errorf("got %#v, want %#v", s.ID1, tc.expectedResult)
			}
		})
	}

	t.Run("direct-call error cases preserve existing Guid", func(t *testing.T) {
		invalid := []struct {
			name string
			in   []byte
		}{
			{"nil slice", nil},
			{"empty slice", []byte{}},
			{"number", []byte("123")},
			{"object", []byte("{}")},
			{"invalid string", []byte(`"not-a-guid"`)},
			{"unquoted 22-char token", []byte("1234567890123456789012")},
			{"missing closing quote", []byte(`"AAAAAAAAAAAAAAAAAAAAAA`)},
			{"missing opening quote", []byte(`AAAAAAAAAAAAAAAAAAAAAA"`)},
			{"single-quoted", []byte(`'AAAAAAAAAAAAAAAAAAAAAA'`)},
			{"extra leading byte", []byte(`X"AAAAAAAAAAAAAAAAAAAAAA"`)},
			{"extra trailing byte", []byte(`"AAAAAAAAAAAAAAAAAAAAAA"X`)},
			{"wrong delimiters", []byte(`[AAAAAAAAAAAAAAAAAAAAAA]`)},
			{"invalid char late in string", []byte(`"AAAAAAAAAAAAAAAAAAAA!!"`)},
		}
		for _, tc := range invalid {
			t.Run(tc.name, func(t *testing.T) {
				g := testUUID
				if err := g.UnmarshalJSON(tc.in); err == nil {
					t.Errorf("UnmarshalJSON(%q) should have failed, got nil error", tc.in)
				}
				if g != testUUID {
					t.Errorf("UnmarshalJSON(%q) mutated Guid on error: got %v, want %v", tc.in, g, testUUID)
				}
			})
		}

		t.Run("direct-call valid quoted value", func(t *testing.T) {
			g := testUUID
			if err := g.UnmarshalJSON([]byte(`"AAAAAAAAAAAAAAAAAAAAAA"`)); err != nil {
				t.Errorf("UnmarshalJSON failed on valid quoted value: %v", err)
			}
			if g != Nil() {
				t.Errorf("got %v, want Nil", g)
			}
		})
	})
}

func TestFromBytes(t *testing.T) {
	g1 := New()
	g2, err := FromBytes(g1.UUID[:])
	if err != nil {
		t.Fatalf("FromBytes failed: %v", err)
	}
	if g2 != g1 {
		t.Errorf("FromBytes mismatch: got %v, want %v", g2, g1)
	}

	if _, err := FromBytes(g1.UUID[:15]); !errors.Is(err, ErrInvalidGuidSlice) {
		t.Errorf("FromBytes(15 bytes) err = %v, want %v", err, ErrInvalidGuidSlice)
	}

	// Excess bytes beyond 16 are ignored by contract.
	long := append(slices.Clone(g1.UUID[:]), g1.UUID[:4]...)
	g2, err = FromBytes(long)
	if err != nil {
		t.Errorf("FromBytes failed on long slice: %v", err)
	}
	if g2 != g1 {
		t.Errorf("FromBytes mismatch on long slice: got %v, want %v", g2, g1)
	}

	b := []byte{0x7d, 0x44, 0x48, 0x40, 0x9d, 0xc0, 0x11, 0xd1, 0xb2, 0x45, 0x5f, 0xfd, 0xce, 0x74, 0xfa, 0xd2}
	g2, err = FromBytes(b)
	if err != nil {
		t.Fatalf("FromBytes failed: %v", err)
	}
	if !bytes.Equal(g2.UUID[:], b) {
		t.Fatalf("FromBytes() = %x, want %x", g2.UUID[:], b)
	}
}

func TestReader_Read(t *testing.T) {
	consecutiveByteCount := func(chunk []byte) int {
		if len(chunk) < 2 {
			return len(chunk)
		}
		maxRun, currentRun := 1, 1
		for i := 1; i < len(chunk); i++ {
			if chunk[i] == chunk[i-1] {
				currentRun++
				if currentRun > maxRun {
					maxRun = currentRun
				}
			} else {
				currentRun = 1
			}
		}
		return maxRun
	}

	bufLens := make([]int, 0, 1000*512+16)
	for range 1000 {
		for i := range 512 {
			bufLens = append(bufLens, i)
		}
	}
	bufLens = append(bufLens, 0, 1, 8, 256, 511, 511, 511, 511, 512, 513, 1024, 4096)

	for _, bufLen := range bufLens {
		buf := make([]byte, bufLen)
		n, err := Reader.Read(buf)
		if err != nil {
			t.Fatalf("Reader.Read(%d) returned error: %v", bufLen, err)
		}
		if n != bufLen {
			t.Errorf("Reader.Read(%d) returned n=%d, want %d", bufLen, n, bufLen)
		}
		// 8 identical consecutive bytes has < 2e-9 false-positive probability across ~131 MB.
		const maxAllowedRun = 8
		if consecutiveByteCount(buf) >= maxAllowedRun {
			t.Errorf("Reader.Read(%d) contains >= %d consecutive identical bytes: %x", bufLen, maxAllowedRun, buf)
		}
	}
}

func TestReadFunction(t *testing.T) {
	const bufLen = 32
	buf := make([]byte, bufLen)
	n, err := Read(buf)
	if err != nil {
		t.Fatalf("Read returned error: %v", err)
	}
	if n != bufLen {
		t.Errorf("Read returned n=%d, want %d", n, bufLen)
	}
}

type chunkedReader struct {
	next      byte
	chunkSize int
	failAfter int
	delivered int
	err       error
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if r.failAfter >= 0 && r.delivered >= r.failAfter {
		return 0, r.err
	}
	n := min(len(p), r.chunkSize)
	if r.failAfter >= 0 && r.delivered+n > r.failAfter {
		n = r.failAfter - r.delivered
	}
	for i := range n {
		p[i] = r.next
		r.next++
	}
	r.delivered += n
	return n, nil
}

func TestReadCustomReader(t *testing.T) {
	orig := Reader
	t.Cleanup(func() { Reader = orig })

	t.Run("fills across short reads", func(t *testing.T) {
		Reader = &chunkedReader{next: 1, chunkSize: 3, failAfter: -1}
		buf := make([]byte, 16)
		n, err := Read(buf)
		if err != nil {
			t.Fatalf("Read failed: %v", err)
		}
		if n != len(buf) {
			t.Fatalf("Read returned n=%d, want %d", n, len(buf))
		}
		for i, b := range buf {
			if want := byte(i + 1); b != want {
				t.Fatalf("buf[%d] = %d, want %d", i, b, want)
			}
		}
	})

	t.Run("propagates error on partial read", func(t *testing.T) {
		wantErr := errors.New("boom")
		Reader = &chunkedReader{next: 1, chunkSize: 4, failAfter: 6, err: wantErr}
		buf := make([]byte, 16)
		n, err := Read(buf)
		if !errors.Is(err, wantErr) {
			t.Fatalf("Read err = %v, want %v", err, wantErr)
		}
		if n != 6 {
			t.Fatalf("Read n = %d, want 6", n)
		}
	})

	t.Run("returns ErrUnexpectedEOF on premature EOF", func(t *testing.T) {
		Reader = &chunkedReader{next: 1, chunkSize: 4, failAfter: 5, err: io.EOF}
		buf := make([]byte, 16)
		_, err := Read(buf)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("Read err = %v, want %v", err, io.ErrUnexpectedEOF)
		}
	})
}

func TestReadConcurrent(t *testing.T) {
	const (
		goroutines = 32
		perWorker  = 10_000
	)

	var wg sync.WaitGroup
	wg.Add(goroutines)
	results := make([][][GuidByteSize]byte, goroutines)

	for i := range goroutines {
		results[i] = make([][GuidByteSize]byte, perWorker)
		go func(id int) {
			defer wg.Done()
			for j := range perWorker {
				var buf [GuidByteSize]byte
				n, err := Read(buf[:])
				if err != nil || n != GuidByteSize {
					t.Errorf("Read() = (%d, %v), want (%d, nil)", n, err, GuidByteSize)
					return
				}
				results[id][j] = buf
			}
		}(i)
	}
	wg.Wait()

	seen := make(map[[GuidByteSize]byte]struct{}, goroutines*perWorker)
	for _, worker := range results {
		for _, v := range worker {
			if _, exists := seen[v]; exists {
				t.Fatalf("got duplicate entropy from guid.Read: %x", v)
			}
			seen[v] = struct{}{}
		}
	}
}

func TestReadLiteConcurrent(t *testing.T) {
	if n, err := _readerLite.Read(nil); err != nil || n != 0 {
		t.Fatalf("_readerLite.Read(nil) = (%d, %v), want (0, nil)", n, err)
	}

	const (
		goroutines = 32
		perWorker  = 10_000
	)

	var wg sync.WaitGroup
	wg.Add(goroutines)
	results := make([][][GuidByteSize]byte, goroutines)

	for i := range goroutines {
		results[i] = make([][GuidByteSize]byte, perWorker)
		go func(id int) {
			defer wg.Done()
			for j := range perWorker {
				var buf [GuidByteSize]byte
				n, err := _readerLite.Read(buf[:])
				if err != nil || n != GuidByteSize {
					t.Errorf("_readerLite.Read() = (%d, %v), want (%d, nil)", n, err, GuidByteSize)
					return
				}
				results[id][j] = buf
			}
		}(i)
	}
	wg.Wait()

	seen := make(map[[GuidByteSize]byte]struct{}, goroutines*perWorker)
	for _, worker := range results {
		for _, v := range worker {
			if _, exists := seen[v]; exists {
				t.Fatalf("got duplicate entropy from _readerLite.Read: %x", v)
			}
			seen[v] = struct{}{}
		}
	}
}

func TestGuid_Compare(t *testing.T) {
	base := Guid{UUID: [16]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}

	tests := []struct {
		name     string
		g1, g2   Guid
		expected int
	}{
		{
			name:     "Equal GUIDs (returns 0)",
			g1:       base,
			g2:       base,
			expected: 0,
		},
		{
			name:     "High 64-bit smaller (returns -1)",
			g1:       Guid{UUID: [16]byte{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}},
			g2:       base,
			expected: -1,
		},
		{
			name:     "High 64-bit larger (returns +1)",
			g1:       Guid{UUID: [16]byte{0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}},
			g2:       base,
			expected: 1,
		},
		{
			name:     "High equal, Low smaller (returns -1)",
			g1:       Guid{UUID: [16]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}},
			g2:       base,
			expected: -1,
		},
		{
			name:     "High equal, Low larger (returns +1)",
			g1:       Guid{UUID: [16]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}},
			g2:       base,
			expected: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.g1.Compare(tt.g2); got != tt.expected {
				t.Errorf("Compare() = %d, want %d", got, tt.expected)
			}
		})
	}
}

func TestGuidPG_Compare(t *testing.T) {
	base := GuidPG{Guid: Guid{UUID: [16]byte{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}}
	tests := []struct {
		name     string
		other    GuidPG
		expected int
	}{
		{
			name:     "less",
			other:    GuidPG{Guid: Guid{UUID: [16]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}},
			expected: -1,
		},
		{
			name:     "equal",
			other:    base,
			expected: 0,
		},
		{
			name:     "greater",
			other:    GuidPG{Guid: Guid{UUID: [16]byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}}},
			expected: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := base.Compare(tt.other); got != tt.expected {
				t.Errorf("Compare() = %d, want %d", got, tt.expected)
			}
		})
	}
}

// sqlServerCompareOracle implements Microsoft SqlGuid.CompareTo directly on raw SQL Server bytes.
func sqlServerCompareOracle(a, b GuidSS) int {
	sa := a.SQLServerBytes()
	sb := b.SQLServerBytes()
	for _, i := range [16]int{10, 11, 12, 13, 14, 15, 8, 9, 6, 7, 4, 5, 0, 1, 2, 3} {
		if sa[i] < sb[i] {
			return -1
		}
		if sa[i] > sb[i] {
			return 1
		}
	}
	return 0
}

func TestGuidSS_Compare(t *testing.T) {
	// Most-significant to least-significant byte indices in RFC big-endian UUID layout.
	rfcPriorityOrder := []int{10, 11, 12, 13, 14, 15, 8, 9, 7, 6, 5, 4, 3, 2, 1, 0}

	var zero GuidSS
	if got := zero.Compare(zero); got != 0 {
		t.Errorf("Compare(equal) = %d, want 0", got)
	}

	// Verify strict precedence: setting a higher-priority byte to 1 must beat setting all lower-priority bytes to 0xFF.
	for i := range len(rfcPriorityOrder) - 1 {
		var hi, lo GuidSS
		hi.UUID[rfcPriorityOrder[i]] = 1
		for _, lowIdx := range rfcPriorityOrder[i+1:] {
			lo.UUID[lowIdx] = 0xFF
		}
		if got := hi.Compare(lo); got != 1 {
			t.Errorf("priority[%d] (UUID[%d]=1) vs lower bytes=0xFF: got %d, want +1", i, rfcPriorityOrder[i], got)
		}
		if got := lo.Compare(hi); got != -1 {
			t.Errorf("reverse priority[%d]: got %d, want -1", i, got)
		}
	}

	// Cross-check random pairs (both distinct timestamps and equal timestamps to exercise low 64 bits) against oracle.
	ts := time.Now().UnixNano()
	for range 2000 {
		a := newSS(ts)
		b := newSS(ts)
		if got, want := a.Compare(b), sqlServerCompareOracle(a, b); got != want {
			t.Fatalf("same-ts Compare(%x, %x) = %d, oracle = %d", a.UUID, b.UUID, got, want)
		}
		c := GuidSS{Guid: New()}
		d := GuidSS{Guid: New()}
		if got, want := c.Compare(d), sqlServerCompareOracle(c, d); got != want {
			t.Fatalf("random Compare(%x, %x) = %d, oracle = %d", c.UUID, d.UUID, got, want)
		}
	}
}

func TestGuidSS_SQLServerBytes_RoundTrip(t *testing.T) {
	src := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	wantUUID := [16]byte{3, 2, 1, 0, 5, 4, 7, 6, 8, 9, 10, 11, 12, 13, 14, 15}

	var g GuidSS
	if err := g.LoadFromSQLServerBytes(src); err != nil {
		t.Fatalf("LoadFromSQLServerBytes() unexpected error: %v", err)
	}
	if g.UUID != wantUUID {
		t.Errorf("LoadFromSQLServerBytes() = %v, want %v", g.UUID, wantUUID)
	}

	gotBytes := g.SQLServerBytes()
	if !bytes.Equal(gotBytes[:], src) {
		t.Errorf("SQLServerBytes() = %v, want %v", gotBytes, src)
	}

	for _, bad := range [][]byte{nil, {}, make([]byte, GuidByteSize-1), make([]byte, GuidByteSize+1)} {
		before := g
		if err := g.LoadFromSQLServerBytes(bad); !errors.Is(err, ErrInvalidGuidSlice) {
			t.Errorf("LoadFromSQLServerBytes(%d bytes) err = %v, want %v", len(bad), err, ErrInvalidGuidSlice)
		}
		if g != before {
			t.Errorf("LoadFromSQLServerBytes(%d bytes) mutated GuidSS on error", len(bad))
		}
	}
}

func TestGuidSS_Compare_SQLServerOrdering(t *testing.T) {
	mustSS := func(s string) GuidSS {
		return GuidSS{Guid: Guid{UUID: uuid.MustParse(s)}}
	}

	values := []GuidSS{
		mustSS("00000000-0000-0000-0000-000000000011"),
		mustSS("00000000-0000-0000-0000-000000001100"),
		mustSS("00000000-0000-0000-0000-000000110000"),
		mustSS("00000000-0000-0000-0000-000011000000"),
		mustSS("00000000-0000-0000-0000-001100000000"),
		mustSS("00000000-0000-0000-0000-110000000000"),
		mustSS("00000000-0000-0000-0011-000000000000"),
		mustSS("00000000-0000-0000-1100-000000000000"),
		mustSS("00000000-0000-0011-0000-000000000000"),
		mustSS("00000000-0000-1100-0000-000000000000"),
		mustSS("00000000-0011-0000-0000-000000000000"),
		mustSS("00000000-1100-0000-0000-000000000000"),
		mustSS("00000011-0000-0000-0000-000000000000"),
		mustSS("00001100-0000-0000-0000-000000000000"),
		mustSS("00110000-0000-0000-0000-000000000000"),
		mustSS("11000000-0000-0000-0000-000000000000"),
	}

	// Exact SQL Server ORDER BY / .NET SqlGuid.CompareTo ascending order.
	// Groups 1-3 are stored little-endian in SQL Server uniqueidentifier bytes.
	expected := []GuidSS{
		mustSS("11000000-0000-0000-0000-000000000000"),
		mustSS("00110000-0000-0000-0000-000000000000"),
		mustSS("00001100-0000-0000-0000-000000000000"),
		mustSS("00000011-0000-0000-0000-000000000000"),
		mustSS("00000000-1100-0000-0000-000000000000"),
		mustSS("00000000-0011-0000-0000-000000000000"),
		mustSS("00000000-0000-1100-0000-000000000000"),
		mustSS("00000000-0000-0011-0000-000000000000"),
		mustSS("00000000-0000-0000-0011-000000000000"),
		mustSS("00000000-0000-0000-1100-000000000000"),
		mustSS("00000000-0000-0000-0000-000000000011"),
		mustSS("00000000-0000-0000-0000-000000001100"),
		mustSS("00000000-0000-0000-0000-000000110000"),
		mustSS("00000000-0000-0000-0000-000011000000"),
		mustSS("00000000-0000-0000-0000-001100000000"),
		mustSS("00000000-0000-0000-0000-110000000000"),
	}

	// Verify expected itself agrees with the raw-byte SQL Server oracle.
	oracleSorted := slices.Clone(values)
	slices.SortFunc(oracleSorted, sqlServerCompareOracle)
	if !slices.Equal(oracleSorted, expected) {
		t.Fatalf("expected slice disagrees with SQL Server oracle:\n oracle: %v\n expect: %v", oracleSorted, expected)
	}

	for iteration := range 100 {
		sorted := slices.Clone(values)
		rand.Shuffle(len(sorted), func(i, j int) {
			sorted[i], sorted[j] = sorted[j], sorted[i]
		})
		slices.SortFunc(sorted, GuidSS.Compare)
		if !slices.Equal(sorted, expected) {
			t.Fatalf("unexpected SQL Server ordering [iteration %d]:\n got:  %v\n want: %v", iteration, sorted, expected)
		}
	}
}

func TestNewString(t *testing.T) {
	s := NewString()
	if len(s) != GuidBase64UrlByteSize {
		t.Errorf("NewString() length = %d, want %d", len(s), GuidBase64UrlByteSize)
	}
	if _, err := Parse(s); err != nil {
		t.Errorf("NewString() returned invalid Guid string: %v", err)
	}
}

func TestSortableGuids(t *testing.T) {
	t.Run("GuidPG", func(t *testing.T) {
		// > 511 iterations ensures randUint64() crosses multiple 4088-byte cache refills.
		const count = 2000
		seen := make(map[Guid]struct{}, count)
		for range count {
			g := NewPG()
			if _, dup := seen[g.Guid]; dup {
				t.Fatalf("Duplicate PostgreSQL-compatible Guid found: %s", g)
			}
			seen[g.Guid] = struct{}{}
		}

		gFixed := newPG(0x1122334455667788)
		if got := hex.EncodeToString(gFixed.UUID[:8]); got != "1122334455667788" {
			t.Errorf("newPG timestamp hex = %s, want 1122334455667788", got)
		}

		ts1 := time.Now().UnixNano()
		ts2 := ts1 + 1000
		g1 := newPG(ts1)
		g2 := newPG(ts2)

		if got := g1.Timestamp().UnixNano(); got != ts1 {
			t.Errorf("GuidPG timestamp = %d, want %d", got, ts1)
		}
		if g1.Compare(g2) >= 0 || bytes.Compare(g1.UUID[:], g2.UUID[:]) >= 0 {
			t.Errorf("GuidPGs not sortable: g1=%x g2=%x", g1.UUID, g2.UUID)
		}
	})

	t.Run("GuidSS", func(t *testing.T) {
		const count = 2000
		seen := make(map[Guid]struct{}, count)
		for range count {
			g := NewSS()
			if _, dup := seen[g.Guid]; dup {
				t.Fatalf("Duplicate SQL Server-compatible Guid found: %s", g)
			}
			seen[g.Guid] = struct{}{}
		}

		gFixed := newSS(0x1122334455667788)
		if got := hex.EncodeToString(gFixed.UUID[8:]); got != "7788112233445566" {
			t.Errorf("newSS timestamp hex = %s, want 7788112233445566", got)
		}

		ts1 := int64(0x0000ffffffffffff)
		ts2 := int64(0x0001000000000000)

		g1 := newSS(ts1)
		if got := g1.Timestamp().UnixNano(); got != ts1 {
			t.Errorf("GuidSS timestamp = %d, want %d", got, ts1)
		}
		g2 := newSS(ts2)
		if g1.Compare(g2) >= 0 {
			t.Errorf("GuidSS timestamps not sortable: g1=%x g2=%x", g1.UUID, g2.UUID)
		}
	})

	t.Run("CollisionCheck", func(t *testing.T) {
		if NewPG().Guid == NewSS().Guid {
			t.Error("NewPG() and NewSS() produced the same Guid")
		}
	})
}

func TestNewLastByteIsRandom(t *testing.T) {
	lastBytes := make(map[byte]struct{}, 256)
	for range 1000 {
		lastBytes[New().UUID[GuidByteSize-1]] = struct{}{}
	}
	if len(lastBytes) < 128 {
		t.Fatalf("New() produced only %d distinct last-byte values", len(lastBytes))
	}
}

func TestCachePoolGetPut(t *testing.T) {
	for range 10 {
		ci := guidCachePool.Get()
		_ = ci.(*guidCache)
		guidCachePool.Put(ci)
	}
}

func TestNew_ConcurrentPoolExhaustion(t *testing.T) {
	const (
		numGoroutines = 100
		opsPerRoutine = 10_000
		totalGuids    = numGoroutines * opsPerRoutine
	)

	results := make([][]Guid, numGoroutines)
	for i := range results {
		results[i] = make([]Guid, opsPerRoutine)
	}

	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	stopGC := make(chan struct{})
	go func() {
		ticker := time.NewTicker(1 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopGC:
				return
			case <-ticker.C:
				runtime.GC()
			}
		}
	}()

	for workerID := range numGoroutines {
		go func(id int) {
			defer wg.Done()
			for i := range opsPerRoutine {
				results[id][i] = New()
			}
		}(workerID)
	}

	wg.Wait()
	close(stopGC)

	seen := make(map[Guid]struct{}, totalGuids)
	for _, workerGuids := range results {
		for _, g := range workerGuids {
			if g == Nil() {
				t.Error("New() returned Nil Guid during pool exhaustion stress")
			}
			if _, exists := seen[g]; exists {
				t.Fatalf("Duplicate GUID detected under concurrent pool exhaustion: %s", g)
			}
			seen[g] = struct{}{}
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("AAAAAAAAAAAAAAAAAAAAAA")
	f.Add("_____________________w")
	f.Add("AAAAAAAAAAAAAAAAAAAAAB")
	f.Add("not-a-guid")
	f.Add("")
	f.Add("AAAAAAAAAAAAAAAAAAAAAA==")
	f.Add("1234567890123456789012")
	f.Add("!@#$%^&*()_+{}|")
	f.Add("こんaにちは世ち")

	f.Fuzz(func(t *testing.T, s string) {
		g, err := Parse(s)
		if err != nil {
			return
		}
		if len(s) != GuidBase64UrlByteSize {
			t.Errorf("Parse succeeded for wrong length: %q", s)
		}
		if s2 := g.String(); s2 != s {
			t.Errorf("Canonical round-trip mismatch: Parse(%q).String() = %q", s, s2)
		}
	})
}

func FuzzParseBytes(f *testing.F) {
	f.Add([]byte("AAAAAAAAAAAAAAAAAAAAAA"))
	f.Add([]byte("_____________________w"))
	f.Add([]byte("AAAAAAAAAAAAAAAAAAAAAB"))
	f.Add([]byte("not-a-guid"))
	f.Add([]byte(""))
	f.Add([]byte("AAAAAAAAAAAAAAAAAAAAAA=="))
	f.Add([]byte("1234567890123456789012"))
	f.Add([]byte("!@#$%^&*()_+{}|"))
	f.Add([]byte("こんaにちは世ち"))

	f.Fuzz(func(t *testing.T, b []byte) {
		g, err := ParseBytes(b)
		if err != nil {
			return
		}
		if len(b) != GuidBase64UrlByteSize {
			t.Errorf("ParseBytes succeeded for wrong length: %q", b)
		}
		if s := g.String(); s != string(b) {
			t.Errorf("Canonical round-trip mismatch: ParseBytes(%q).String() = %q", b, s)
		}
	})
}

func TestMustParse_Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustParse() did not panic on invalid input")
		}
	}()
	_ = MustParse("FBzYOSdp3VEBK7jzXP#leA")
}

func TestStaticError_Error(t *testing.T) {
	tests := []struct {
		err      error
		expected string
	}{
		{
			err:      ErrInvalidBase64UrlGuidEncoding,
			expected: "invalid Base64Url Guid encoding (invalid characters, non-zero padding bits, or length != 22)",
		},
		{
			err:      ErrInvalidGuidSlice,
			expected: "invalid Guid slice (length != 16 bytes)",
		},
		{
			err:      ErrBufferTooSmallBase64Url,
			expected: "buffer is too small (length < 22 bytes)",
		},
		{
			err:      staticError("custom static error"),
			expected: "custom static error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.expected {
				t.Errorf("Error() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func ExampleNew() {
	g := New()     // new random Guid
	fmt.Println(g) // calls g.String(), which returns the Base64Url encoded string
}

func ExampleGuid_String() {
	// g is a 16-byte Guid represented as a hex string "0123456789abcdef1032547698badcfe"
	g := Guid{UUID: [16]byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x10, 0x32, 0x54, 0x76, 0x98, 0xba, 0xdc, 0xfe}}
	fmt.Println(g)      // calls g.String(), which returns the Base64Url encoded string
	fmt.Println(g.UUID) // calls g.UUID.String(), which returns the standard UUID string representation
	// Output:
	// ASNFZ4mrze8QMlR2mLrc_g
	// 01234567-89ab-cdef-1032-547698badcfe
}

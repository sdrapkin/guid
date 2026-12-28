//go:build go1.27

package guid

import (
	cryptoRand "crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sync"
	"testing"
	"uuid"
)

//*******************
// Benchmarks:
//   set GOAMD64=v3
//   go test -bench=. -benchmem -benchtime=4s
//
// Compare runs with benchstat:
//   go test -bench=. -benchmem -count=6 > new.txt
//   benchstat old.txt new.txt
//*******************

/* [2026-12-28]
C:\Code\Go\guid>go test -bench="(.*)" -benchmem -benchtime=1s
goos: windows
goarch: amd64
pkg: github.com/sdrapkin/guid
cpu: Intel(R) Core(TM) i7-10510U CPU @ 1.80GHz
Benchmark_guid_New_x10-8                                 4511024               259.1 ns/op             0 B/op          0 allocs/op
Benchmark_CryptoRand_Read_16bytes_x10-8                   715712              1732 ns/op               0 B/op          0 allocs/op
Benchmark_guid_ReaderRead_16bytes_x10-8                  3310119               356.9 ns/op             0 B/op          0 allocs/op
Benchmark_guid_NewPG_x10-8                               3370485               348.9 ns/op             0 B/op          0 allocs/op
Benchmark_guid_NewSS_x10-8                               3231502               371.6 ns/op             0 B/op          0 allocs/op
Benchmark_guid_New_Parallel_x10-8                       17175810                91.76 ns/op            0 B/op          0 allocs/op
Benchmark_guid_NewPG_Parallel_x10-8                      9434792               129.2 ns/op             0 B/op          0 allocs/op
Benchmark_guid_NewSS_Parallel_x10-8                      8822964               137.0 ns/op             0 B/op          0 allocs/op
Benchmark_guid_NewString_x10-8                           1355142               809.3 ns/op           240 B/op         10 allocs/op
Benchmark_guid_String_x10-8                              3045307               396.2 ns/op           240 B/op         10 allocs/op
Benchmark_guid_NewString_Parallel_x10-8                  3660660               441.8 ns/op           240 B/op         10 allocs/op
Benchmark_uuid_New_x10-8                                  548619              2098 ns/op               0 B/op          0 allocs/op
Benchmark_uuid_NewV7_x10-8                                615438              1817 ns/op               0 B/op          0 allocs/op
Benchmark_uuid_String_x10-8                              1557554               754.2 ns/op           480 B/op         10 allocs/op
Benchmark_uuid_New_Parallel_x10-8                        1956345               719.6 ns/op             0 B/op          0 allocs/op
Benchmark_uuid_NewV7_Parallel_x10-8                       326592              3254 ns/op               0 B/op          0 allocs/op
Benchmark_guid_String_x20-8                              1260933               988.6 ns/op           480 B/op         20 allocs/op
Benchmark_base64_RawURLEncoding_EncodeToString_x20-8     1000000              1071 ns/op             480 B/op         20 allocs/op
Benchmark_guid_EncodeBase64URL_x20-8                     3407974               337.1 ns/op             0 B/op          0 allocs/op
Benchmark_base64_RawURLEncoding_Encode_x20-8             3010216               398.8 ns/op             0 B/op          0 allocs/op
Benchmark_guid_Parse_x20-8                               3024508               389.7 ns/op             0 B/op          0 allocs/op
Benchmark_base64_RawURLEncoding_DecodeString_x20-8        986176              1163 ns/op             320 B/op         20 allocs/op
Benchmark_guid_DecodeBase64URL_x20-8                     4094431               279.1 ns/op             0 B/op          0 allocs/op
Benchmark_base64_RawURLEncoding_Decode_x20-8             1904126               652.9 ns/op             0 B/op          0 allocs/op
Benchmark_guid_AppendText_x20-8                          3081789               382.9 ns/op             0 B/op          0 allocs/op
Benchmark_guid_AppendBinary_x20-8                       25598088                46.96 ns/op            0 B/op          0 allocs/op
Benchmark_guid_MarshalJSON_x20-8                         1424820               859.1 ns/op           480 B/op         20 allocs/op
Benchmark_guid_UnmarshalJSON_x20-8                       3363842               330.8 ns/op             0 B/op          0 allocs/op
Benchmark_guid_Compare_x20-8                             4744623               249.7 ns/op             0 B/op          0 allocs/op
Benchmark_guidSS_Compare_x20-8                          12844911                97.78 ns/op            0 B/op          0 allocs/op
Benchmark_guidSS_SQLServerBytes_RoundTrip_x20-8          2017688               576.5 ns/op             0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G1-8          31493416                51.63 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G2-8          19003398                58.21 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G4-8          18895405                64.56 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G8-8          19894360                59.01 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G16-8         17025622                59.68 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G32-8         20598028                62.92 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_CachePool_GetPut_x10/G64-8         19483555                59.49 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G1-8                  12955240               107.9 ns/op             0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G2-8                  10516896               103.4 ns/op             0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G4-8                  11406789                98.34 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G8-8                  10981418               106.4 ns/op             0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G16-8                 12015723                97.11 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G32-8                 12447344                96.12 ns/op            0 B/op          0 allocs/op
Benchmark_Concurrent_guid_New_x10/G64-8                 12283050               102.0 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([0]byte)-8                  210849358                5.066 ns/op           0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([0]byte)-8            10270120               103.8 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([1]byte)-8                  57925122                21.77 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([1]byte)-8             8032396               141.2 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([2]byte)-8                  55895065                22.15 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([2]byte)-8             8446444               140.3 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([4]byte)-8                  47127018                25.26 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([4]byte)-8             7175492               157.8 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([8]byte)-8                  40438214                29.15 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([8]byte)-8             7556560               159.2 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([16]byte)-8                 38415612                29.93 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([16]byte)-8            7331226               164.1 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([32]byte)-8                 32413246                38.32 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([32]byte)-8            5806616               199.2 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([64]byte)-8                 21189694                54.36 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([64]byte)-8            4724718               248.9 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([128]byte)-8                13976858                87.68 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([128]byte)-8           3503374               338.9 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([256]byte)-8                 7796287               155.7 ns/op             0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([256]byte)-8           3160974               392.4 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([512]byte)-8                 3779422               303.2 ns/op             0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([512]byte)-8           2557190               474.4 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([513]byte)-8                 2363149               517.3 ns/op             0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([513]byte)-8           2264916               522.5 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([1024]byte)-8                1799182               669.2 ns/op             0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([1024]byte)-8          1794711               658.6 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([2048]byte)-8                1000000              1074 ns/op               0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([2048]byte)-8          1000000              1050 ns/op               0 B/op          0 allocs/op
=================================
BenchmarkReadPerf/Guid_Read([4096]byte)-8                 665361              1783 ns/op               0 B/op          0 allocs/op
BenchmarkReadPerf/cryptoRand_Read([4096]byte)-8           674770              1812 ns/op               0 B/op          0 allocs/op
=================================
BenchmarkReadPerf_Parallel/Guid_Read([16]byte)-8        123368413               12.45 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf_Parallel/cryptoRand_Read([16]byte)-8  13381461                92.25 ns/op            0 B/op          0 allocs/op
=================================
BenchmarkReadPerf_Parallel/Guid_Read([64]byte)-8        43021545                26.05 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf_Parallel/cryptoRand_Read([64]byte)-8   8138450               127.9 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf_Parallel/Guid_Read([256]byte)-8       15189776                79.42 ns/op            0 B/op          0 allocs/op
BenchmarkReadPerf_Parallel/cryptoRand_Read([256]byte)-8                  5700099               217.9 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf_Parallel/Guid_Read([512]byte)-8                        7843321               144.6 ns/op             0 B/op          0 allocs/op
BenchmarkReadPerf_Parallel/cryptoRand_Read([512]byte)-8                  5515802               227.8 ns/op             0 B/op          0 allocs/op
=================================
BenchmarkReadPerf_Parallel/Guid_Read([1024]byte)-8                       3179839               321.4 ns/op             0 B/op          0 allocs/op
BenchmarkReadPerf_Parallel/cryptoRand_Read([1024]byte)-8                 4191928               303.5 ns/op             0 B/op          0 allocs/op
*/

// Package-level sinks prevent dead-code elimination in single-threaded benchmarks.
var (
	benchmarkStringSink string
	benchmarkBytesSink  []byte
	benchmarkGuidSink   Guid
	benchmarkIntSink    int
	benchmarkBoolSink   bool
)

//==============================================
// Shared Benchmark Fixtures
//==============================================

var (
	benchSetupOnce    sync.Once
	benchGuids        []Guid
	benchBase64Strs   []string
	benchBase64Bytes  [][]byte
	benchJSONBytes    [][]byte
	benchGuidSSPairs  [][2]GuidSS
	benchSQLServerRaw [][GuidByteSize]byte
)

func setupBenchData() {
	benchSetupOnce.Do(func() {
		n := len(testcases)
		benchGuids = make([]Guid, n)
		benchBase64Strs = make([]string, n)
		benchBase64Bytes = make([][]byte, n)
		benchJSONBytes = make([][]byte, n)
		benchGuidSSPairs = make([][2]GuidSS, n)
		benchSQLServerRaw = make([][GuidByteSize]byte, n)

		for i, tc := range testcases {
			raw, err := hex.DecodeString(tc.guidAsHex)
			if err != nil {
				panic(fmt.Sprintf("failed to decode hex string %q: %v", tc.guidAsHex, err))
			}
			var g Guid
			copy(g.UUID[:], raw)

			benchGuids[i] = g
			benchBase64Strs[i] = tc.base64Url
			benchBase64Bytes[i] = []byte(tc.base64Url)
			benchJSONBytes[i] = []byte(`"` + tc.base64Url + `"`)
			benchSQLServerRaw[i] = (GuidSS{Guid: g}).SQLServerBytes()
		}

		// Half of the pairs differ in the high 64 bits (timestamp); the other half share
		// identical high 64 bits so GuidSS.Compare exercises the low-64-bit tie-breaker.
		for i := range n {
			a := GuidSS{Guid: benchGuids[i]}
			b := GuidSS{Guid: benchGuids[(i+1)%n]}
			if i%2 == 1 {
				copy(b.UUID[8:16], a.UUID[8:16])
			}
			benchGuidSSPairs[i] = [2]GuidSS{a, b}
		}
	})
}

//==============================================
// Generation Benchmarks
//==============================================

func Benchmark_guid_New_x10(b *testing.B) {
	for b.Loop() {
		_ = New()
		_ = New()
		_ = New()
		_ = New()
		_ = New()

		_ = New()
		_ = New()
		_ = New()
		_ = New()
		_ = New()
	}
}

func Benchmark_CryptoRand_Read_16bytes_x10(b *testing.B) {
	var g Guid
	dst := g.UUID[:]
	for b.Loop() {
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)

		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
		_, _ = cryptoRand.Read(dst)
	}
}

func Benchmark_guid_ReaderRead_16bytes_x10(b *testing.B) {
	var g Guid
	dst := g.UUID[:]
	for b.Loop() {
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)

		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
		_, _ = Reader.Read(dst)
	}
}

func Benchmark_guid_NewPG_x10(b *testing.B) {
	for b.Loop() {
		_ = NewPG()
		_ = NewPG()
		_ = NewPG()
		_ = NewPG()
		_ = NewPG()

		_ = NewPG()
		_ = NewPG()
		_ = NewPG()
		_ = NewPG()
		_ = NewPG()
	}
}

func Benchmark_guid_NewSS_x10(b *testing.B) {
	for b.Loop() {
		_ = NewSS()
		_ = NewSS()
		_ = NewSS()
		_ = NewSS()
		_ = NewSS()

		_ = NewSS()
		_ = NewSS()
		_ = NewSS()
		_ = NewSS()
		_ = NewSS()
	}
}

func Benchmark_guid_New_Parallel_x10(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = New()
			_ = New()
			_ = New()
			_ = New()
			_ = New()

			_ = New()
			_ = New()
			_ = New()
			_ = New()
			_ = New()
		}
	})
}

func Benchmark_guid_NewPG_Parallel_x10(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = NewPG()
			_ = NewPG()
			_ = NewPG()
			_ = NewPG()
			_ = NewPG()

			_ = NewPG()
			_ = NewPG()
			_ = NewPG()
			_ = NewPG()
			_ = NewPG()
		}
	})
}

func Benchmark_guid_NewSS_Parallel_x10(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = NewSS()
			_ = NewSS()
			_ = NewSS()
			_ = NewSS()
			_ = NewSS()

			_ = NewSS()
			_ = NewSS()
			_ = NewSS()
			_ = NewSS()
			_ = NewSS()
		}
	})
}

func Benchmark_guid_NewString_x10(b *testing.B) {
	for b.Loop() {
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()

		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
		benchmarkStringSink = NewString()
	}
}

func Benchmark_guid_String_x10(b *testing.B) {
	guid01 := New()
	guid02 := New()
	guid03 := New()
	guid04 := New()
	guid05 := New()
	guid06 := New()
	guid07 := New()
	guid08 := New()
	guid09 := New()
	guid10 := New()

	for b.Loop() {
		benchmarkStringSink = guid01.String()
		benchmarkStringSink = guid02.String()
		benchmarkStringSink = guid03.String()
		benchmarkStringSink = guid04.String()
		benchmarkStringSink = guid05.String()

		benchmarkStringSink = guid06.String()
		benchmarkStringSink = guid07.String()
		benchmarkStringSink = guid08.String()
		benchmarkStringSink = guid09.String()
		benchmarkStringSink = guid10.String()
	}
}

func Benchmark_guid_NewString_Parallel_x10(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = NewString()
			_ = NewString()
			_ = NewString()
			_ = NewString()
			_ = NewString()

			_ = NewString()
			_ = NewString()
			_ = NewString()
			_ = NewString()
			_ = NewString()
		}
	})
}

//==============================================
// Stdlib uuid Comparison Benchmarks
//==============================================

func Benchmark_uuid_New_x10(b *testing.B) {
	for b.Loop() {
		_ = uuid.New()
		_ = uuid.New()
		_ = uuid.New()
		_ = uuid.New()
		_ = uuid.New()

		_ = uuid.New()
		_ = uuid.New()
		_ = uuid.New()
		_ = uuid.New()
		_ = uuid.New()
	}
}

func Benchmark_uuid_NewV7_x10(b *testing.B) {
	for b.Loop() {
		_ = uuid.NewV7()
		_ = uuid.NewV7()
		_ = uuid.NewV7()
		_ = uuid.NewV7()
		_ = uuid.NewV7()

		_ = uuid.NewV7()
		_ = uuid.NewV7()
		_ = uuid.NewV7()
		_ = uuid.NewV7()
		_ = uuid.NewV7()
	}
}

func Benchmark_uuid_String_x10(b *testing.B) {
	uuid01 := uuid.New()
	uuid02 := uuid.New()
	uuid03 := uuid.New()
	uuid04 := uuid.New()
	uuid05 := uuid.New()
	uuid06 := uuid.New()
	uuid07 := uuid.New()
	uuid08 := uuid.New()
	uuid09 := uuid.New()
	uuid10 := uuid.New()

	for b.Loop() {
		benchmarkStringSink = uuid01.String()
		benchmarkStringSink = uuid02.String()
		benchmarkStringSink = uuid03.String()
		benchmarkStringSink = uuid04.String()
		benchmarkStringSink = uuid05.String()

		benchmarkStringSink = uuid06.String()
		benchmarkStringSink = uuid07.String()
		benchmarkStringSink = uuid08.String()
		benchmarkStringSink = uuid09.String()
		benchmarkStringSink = uuid10.String()
	}
}

func Benchmark_uuid_New_Parallel_x10(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = uuid.New()
			_ = uuid.New()
			_ = uuid.New()
			_ = uuid.New()
			_ = uuid.New()

			_ = uuid.New()
			_ = uuid.New()
			_ = uuid.New()
			_ = uuid.New()
			_ = uuid.New()
		}
	})
}

func Benchmark_uuid_NewV7_Parallel_x10(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = uuid.NewV7()
			_ = uuid.NewV7()
			_ = uuid.NewV7()
			_ = uuid.NewV7()
			_ = uuid.NewV7()

			_ = uuid.NewV7()
			_ = uuid.NewV7()
			_ = uuid.NewV7()
			_ = uuid.NewV7()
			_ = uuid.NewV7()
		}
	})
}

//==============================================
// Encoding, Decoding & Marshaling Benchmarks
//==============================================

func Benchmark_guid_String_x20(b *testing.B) {
	setupBenchData()
	for b.Loop() {
		for _, g := range benchGuids {
			benchmarkStringSink = g.String()
		}
	}
}

func Benchmark_base64_RawURLEncoding_EncodeToString_x20(b *testing.B) {
	setupBenchData()
	for b.Loop() {
		for _, g := range benchGuids {
			benchmarkStringSink = base64.RawURLEncoding.EncodeToString(g.UUID[:])
		}
	}
}

func Benchmark_guid_EncodeBase64URL_x20(b *testing.B) {
	setupBenchData()
	var buf [GuidBase64UrlByteSize]byte
	dst := buf[:]
	for b.Loop() {
		for _, g := range benchGuids {
			_ = g.EncodeBase64URL(dst)
		}
	}
	benchmarkBytesSink = dst
}

func Benchmark_base64_RawURLEncoding_Encode_x20(b *testing.B) {
	setupBenchData()
	var buf [GuidBase64UrlByteSize]byte
	dst := buf[:]
	for b.Loop() {
		for _, g := range benchGuids {
			base64.RawURLEncoding.Encode(dst, g.UUID[:])
		}
	}
	benchmarkBytesSink = dst
}

func Benchmark_guid_Parse_x20(b *testing.B) {
	setupBenchData()
	for b.Loop() {
		for _, s := range benchBase64Strs {
			benchmarkGuidSink, _ = Parse(s)
		}
	}
}

func Benchmark_base64_RawURLEncoding_DecodeString_x20(b *testing.B) {
	setupBenchData()
	for b.Loop() {
		for _, s := range benchBase64Strs {
			benchmarkBytesSink, _ = base64.RawURLEncoding.DecodeString(s)
		}
	}
}

func Benchmark_guid_DecodeBase64URL_x20(b *testing.B) {
	setupBenchData()
	var dst [GuidByteSize]byte
	for b.Loop() {
		for _, src := range benchBase64Bytes {
			benchmarkBoolSink = DecodeBase64URL(dst[:], src)
		}
	}
}

func Benchmark_base64_RawURLEncoding_Decode_x20(b *testing.B) {
	setupBenchData()
	var dst [GuidByteSize]byte
	for b.Loop() {
		for _, src := range benchBase64Bytes {
			benchmarkIntSink, _ = base64.RawURLEncoding.Decode(dst[:], src)
		}
	}
}

func Benchmark_guid_AppendText_x20(b *testing.B) {
	setupBenchData()
	buf := make([]byte, 0, GuidBase64UrlByteSize*len(benchGuids))
	for b.Loop() {
		buf = buf[:0]
		for _, g := range benchGuids {
			buf, _ = g.AppendText(buf)
		}
	}
	benchmarkBytesSink = buf
}

func Benchmark_guid_AppendBinary_x20(b *testing.B) {
	setupBenchData()
	buf := make([]byte, 0, GuidByteSize*len(benchGuids))
	for b.Loop() {
		buf = buf[:0]
		for _, g := range benchGuids {
			buf, _ = g.AppendBinary(buf)
		}
	}
	benchmarkBytesSink = buf
}

func Benchmark_guid_MarshalJSON_x20(b *testing.B) {
	setupBenchData()
	for b.Loop() {
		for _, g := range benchGuids {
			benchmarkBytesSink, _ = g.MarshalJSON()
		}
	}
}

func Benchmark_guid_UnmarshalJSON_x20(b *testing.B) {
	setupBenchData()
	var g Guid
	for b.Loop() {
		for _, data := range benchJSONBytes {
			_ = g.UnmarshalJSON(data)
		}
	}
	benchmarkGuidSink = g
}

//==============================================
// Comparison & SQL Server Conversion Benchmarks
//==============================================

func Benchmark_guid_Compare_x20(b *testing.B) {
	setupBenchData()
	n := len(benchGuids)
	for b.Loop() {
		sum := 0
		for i := range n {
			sum += benchGuids[i].Compare(benchGuids[(i+1)%n])
		}
		benchmarkIntSink = sum
	}
}

func Benchmark_guidSS_Compare_x20(b *testing.B) {
	setupBenchData()
	for b.Loop() {
		sum := 0
		for _, pair := range benchGuidSSPairs {
			sum += pair[0].Compare(pair[1])
		}
		benchmarkIntSink = sum
	}
}

func Benchmark_guidSS_SQLServerBytes_RoundTrip_x20(b *testing.B) {
	setupBenchData()
	var g GuidSS
	for b.Loop() {
		sum := 0
		for _, raw := range benchSQLServerRaw {
			_ = g.LoadFromSQLServerBytes(raw[:])
			out := g.SQLServerBytes()
			sum += int(out[0])
		}
		benchmarkIntSink = sum
	}
}

//==============================================
// Pool & Concurrency Scaling Benchmarks
//==============================================

// cachePoolGetPut matches New()'s zero-rebox sync.Pool fast path.
func cachePoolGetPut() {
	ci := guidCachePool.Get()
	_ = ci.(*guidCache)
	guidCachePool.Put(ci)
}

func Benchmark_Concurrent_CachePool_GetPut_x10(b *testing.B) {
	// Note: b.SetParallelism(count) launches count * GOMAXPROCS goroutines.
	for _, count := range []int{1, 2, 4, 8, 16, 32, 64} {
		b.Run(fmt.Sprintf("G%d", count), func(b *testing.B) {
			b.SetParallelism(count)
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					cachePoolGetPut()
					cachePoolGetPut()
					cachePoolGetPut()
					cachePoolGetPut()
					cachePoolGetPut()

					cachePoolGetPut()
					cachePoolGetPut()
					cachePoolGetPut()
					cachePoolGetPut()
					cachePoolGetPut()
				}
			})
		})
	}
}

func Benchmark_Concurrent_guid_New_x10(b *testing.B) {
	// Note: b.SetParallelism(count) launches count * GOMAXPROCS goroutines.
	for _, count := range []int{1, 2, 4, 8, 16, 32, 64} {
		b.Run(fmt.Sprintf("G%d", count), func(b *testing.B) {
			b.SetParallelism(count)
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					_ = New()
					_ = New()
					_ = New()
					_ = New()
					_ = New()

					_ = New()
					_ = New()
					_ = New()
					_ = New()
					_ = New()
				}
			})
		})
	}
}

//==============================================
// Read Throughput Benchmarks
//==============================================

var separator = func() { fmt.Println("=================================") }

func BenchmarkReadPerf(b *testing.B) {
	sizes := []int{0, 1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 513, 1024, 2048, 4096}

	for _, size := range sizes {
		buf := make([]byte, size)
		separator()

		b.Run(fmt.Sprintf("Guid_Read([%d]byte)", size), func(b *testing.B) {
			for b.Loop() {
				_, _ = Read(buf)
			}
		})

		b.Run(fmt.Sprintf("cryptoRand_Read([%d]byte)", size), func(b *testing.B) {
			for b.Loop() {
				_, _ = cryptoRand.Read(buf)
			}
		})
	}
}

func BenchmarkReadPerf_Parallel(b *testing.B) {
	sizes := []int{16, 64, 256, 512, 1024}

	for _, size := range sizes {
		separator()

		b.Run(fmt.Sprintf("Guid_Read([%d]byte)", size), func(b *testing.B) {
			b.RunParallel(func(pb *testing.PB) {
				buf := make([]byte, size)
				for pb.Next() {
					_, _ = Read(buf)
				}
			})
		})

		b.Run(fmt.Sprintf("cryptoRand_Read([%d]byte)", size), func(b *testing.B) {
			b.RunParallel(func(pb *testing.PB) {
				buf := make([]byte, size)
				for pb.Next() {
					_, _ = cryptoRand.Read(buf)
				}
			})
		})
	}
}

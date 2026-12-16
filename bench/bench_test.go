// Benchmark harness: every scenario x codec x operation.
//
//	go test ./bench/ -bench=. -benchmem -benchtime=1s -count=3
//	go test ./bench/ -bench='BenchmarkMarshal/MediumOrder' -benchmem
//
// B/op + allocs/op come from -benchmem; MB/s is wire throughput via
// b.SetBytes(len(encoded)). CPU profiles: -cpuprofile / -memprofile.
package bench_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/tillknuesting/golang-protobuf-json/internal/codecs"
)

var sink any

func wire(b *testing.B, s *codecs.Scenario, c codecs.Codec) []byte {
	b.Helper()
	data, err := c.Marshal(s)
	if err != nil {
		b.Fatalf("%s marshal: %v", c.Name, err)
	}
	if _, err := c.Unmarshal(s, data); err != nil { // fail fast before timing garbage
		b.Fatalf("%s unmarshal sanity: %v", c.Name, err)
	}
	return data
}

func BenchmarkMarshal(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		for _, c := range codecs.Codecs() {
			data := wire(b, s, c)
			b.Run(s.Name+"/"+c.Name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					out, err := c.Marshal(s)
					if err != nil {
						b.Fatal(err)
					}
					sink = out
				}
			})
		}
	}
}

func BenchmarkUnmarshal(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		for _, c := range codecs.Codecs() {
			data := wire(b, s, c)
			b.Run(s.Name+"/"+c.Name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					out, err := c.Unmarshal(s, data)
					if err != nil {
						b.Fatal(err)
					}
					sink = out
				}
			})
		}
		pbWire, err := proto.Marshal(s.PBVal)
		if err != nil {
			b.Fatal(err)
		}
		for _, rc := range codecs.ReferenceCodecs() {
			sess := rc.NewSession(s, pbWire)
			dec, err := sess.Unmarshal(pbWire)
			if err != nil {
				b.Fatalf("%s unmarshal sanity: %v", rc.Name, err)
			}
			if !proto.Equal(dec, s.PBVal) {
				b.Fatalf("%s unmarshal sanity mismatch", rc.Name)
			}
			if sess.Release != nil {
				sess.Release()
			}
			b.Run(s.Name+"/"+rc.Name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(pbWire)))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					out, err := sess.Unmarshal(pbWire)
					if err != nil {
						b.Fatal(err)
					}
					sink = out
					if sess.Release != nil {
						sess.Release()
					}
				}
				sink = nil
			})
		}
	}
}

func BenchmarkRoundTrip(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		for _, c := range codecs.Codecs() {
			data := wire(b, s, c)
			b.Run(s.Name+"/"+c.Name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					out, err := c.Marshal(s)
					if err != nil {
						b.Fatal(err)
					}
					dec, err := c.Unmarshal(s, out)
					if err != nil {
						b.Fatal(err)
					}
					sink = dec
				}
			})
		}
	}
}

// BenchmarkMarshalParallel: server-shaped contention (many goroutines
// encoding the same cached value). Restricted to MediumOrder to bound runtime.
func BenchmarkMarshalParallel(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		if s.Name != "MediumOrder" {
			continue
		}
		for _, c := range codecs.Codecs() {
			data := wire(b, s, c)
			b.Run(s.Name+"/"+c.Name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				b.ResetTimer()
				b.RunParallel(func(p *testing.PB) {
					for p.Next() {
						out, err := c.Marshal(s)
						if err != nil {
							b.Fatal(err)
						}
						_ = out
					}
				})
			})
		}
	}
}

// BenchmarkMarshalVTReuseBuf: vtprotobuf writing into a caller-owned,
// reused buffer (SizeVT + MarshalToSizedBufferVT). This is the pooled
// pattern a hot gRPC path would use; labelled separately because reusing
// the output buffer is not available to the other codecs' APIs.
func BenchmarkMarshalVTReuseBuf(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		vt := s.PBVal.(codecs.VTMessage)
		buf := make([]byte, vt.SizeVT())
		b.Run(s.Name+"/vtprotobuf-reusebuf", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(buf)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				n, err := vt.MarshalToSizedBufferVT(buf)
				if err != nil {
					b.Fatal(err)
				}
				sink = buf[:n]
			}
		})
	}
}

// BenchmarkMarshalHyperPBFallback measures proto.Marshal on a decoded
// *hyperpb.Message. hyperpb is read-only and does not implement a custom
// Marshal fast path, so proto.Marshal falls back to generic protoreflect.
func BenchmarkMarshalHyperPBFallback(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		pbWire, err := proto.Marshal(s.PBVal)
		if err != nil {
			b.Fatal(err)
		}
		for _, rc := range codecs.ReferenceCodecs() {
			sess := rc.NewSession(s, pbWire)
			if sess.MarshalFallback == nil {
				continue
			}
			b.Run(s.Name+"/"+rc.Name+"-marshal-fallback", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(pbWire)))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					out, err := sess.MarshalFallback()
					if err != nil {
						b.Fatal(err)
					}
					sink = out
				}
			})
		}
	}
}

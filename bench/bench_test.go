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

	pb "github.com/tillknuesting/golang-protobuf-json/gen/pb"
	"github.com/tillknuesting/golang-protobuf-json/internal/codecs"
)

var (
	sink      any
	sinkBytes []byte
	sinkU64   uint64
)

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

// BenchmarkHyperPBRW measures the tillknuesting/hyperpb-go read/write fork
// (single-pass backward Marshal, MarshalAppend, RoundTrip, and Tier 2
// Read-Modify-Write) when linked via go.work or go.mod replace. Skips cleanly
// on stock upstream buf.build/go/hyperpb v0.1.3.
func BenchmarkHyperPBRW(b *testing.B) {
	for _, s := range codecs.Scenarios() {
		pbWire, err := proto.Marshal(s.PBVal)
		if err != nil {
			b.Fatal(err)
		}
		for _, rc := range codecs.ReferenceCodecs() {
			sess := rc.NewSession(s, pbWire)
			if sess.MarshalDirect == nil || sess.MarshalAppend == nil {
				b.Skip("requires tillknuesting/hyperpb-go read/write fork")
			}

			if rc.Name == "hyperpb" {
				b.Run("Marshal/"+s.Name+"/hyperpb-rw", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					for i := 0; i < b.N; i++ {
						out, err := sess.MarshalDirect()
						if err != nil {
							b.Fatal(err)
						}
						sinkBytes = out
					}
				})
				b.Run("Marshal/"+s.Name+"/hyperpb-rw-proto", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					for i := 0; i < b.N; i++ {
						out, err := sess.MarshalFallback()
						if err != nil {
							b.Fatal(err)
						}
						sinkBytes = out
					}
				})
				b.Run("Marshal/"+s.Name+"/hyperpb-rw-append", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					buf := make([]byte, 0, len(pbWire)+64)
					for i := 0; i < b.N; i++ {
						out, err := sess.MarshalAppend(buf[:0])
						if err != nil {
							b.Fatal(err)
						}
						buf = out
						sinkBytes = out
					}
				})
				b.Run("Unmarshal/"+s.Name+"/hyperpb-rw", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					for i := 0; i < b.N; i++ {
						dec, err := sess.Unmarshal(pbWire)
						if err != nil {
							b.Fatal(err)
						}
						sink = dec
					}
				})
				b.Run("RoundTrip/"+s.Name+"/hyperpb-rw", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					for i := 0; i < b.N; i++ {
						out, err := sess.MarshalDirect()
						if err != nil {
							b.Fatal(err)
						}
						dec, err := sess.Unmarshal(out)
						if err != nil {
							b.Fatal(err)
						}
						sink = dec
					}
				})
			}

			if rc.Name == "hyperpb-arena" {
				b.Run("Unmarshal/"+s.Name+"/hyperpb-rw-arena", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					for i := 0; i < b.N; i++ {
						dec, err := sess.Unmarshal(pbWire)
						if err != nil {
							b.Fatal(err)
						}
						sink = dec
						sess.Release()
					}
					sink = nil
				})
				b.Run("RoundTrip/"+s.Name+"/hyperpb-rw-arena", func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(pbWire)))
					buf := make([]byte, 0, len(pbWire)+64)
					for i := 0; i < b.N; i++ {
						out, err := sess.MarshalAppend(buf[:0])
						if err != nil {
							b.Fatal(err)
						}
						buf = out
						dec, err := sess.Unmarshal(out)
						if err != nil {
							b.Fatal(err)
						}
						sink = dec
						sess.Release()
					}
					sink = nil
				})
				if sess.MutateAndMarshal != nil {
					b.Run("ReadModifyWrite/"+s.Name+"/hyperpb-rw-arena", func(b *testing.B) {
						b.ReportAllocs()
						b.SetBytes(int64(len(pbWire)))
						buf := make([]byte, 0, len(pbWire)+128)
						for i := 0; i < b.N; i++ {
							dec, err := sess.Unmarshal(pbWire)
							if err != nil {
								b.Fatal(err)
							}
							out, err := sess.MutateAndMarshal(dec, buf[:0])
							if err != nil {
								b.Fatal(err)
							}
							buf = out
							sinkBytes = out
							sess.Release()
						}
					})
				}
				if sess.MutateAndMarshalTyped != nil {
					b.Run("ReadModifyWrite/"+s.Name+"/hyperpb-rw-typed", func(b *testing.B) {
						b.ReportAllocs()
						b.SetBytes(int64(len(pbWire)))
						buf := make([]byte, 0, len(pbWire)+128)
						for i := 0; i < b.N; i++ {
							dec, err := sess.Unmarshal(pbWire)
							if err != nil {
								b.Fatal(err)
							}
							out, err := sess.MutateAndMarshalTyped(dec, buf[:0])
							if err != nil {
								b.Fatal(err)
							}
							buf = out
							sinkBytes = out
							sess.Release()
						}
					})
				}
				if sess.ReadFieldsReflect != nil && sess.ReadFieldsTyped != nil && sess.ReadFieldsGoStruct != nil {
					dec, err := sess.Unmarshal(pbWire)
					if err != nil {
						b.Fatal(err)
					}
					b.Run("FieldRead/"+s.Name+"/hyperpb-reflect", func(b *testing.B) {
						b.ReportAllocs()
						var sum uint64
						for i := 0; i < b.N; i++ {
							sum += sess.ReadFieldsReflect(dec)
						}
						sinkU64 = sum
					})
					b.Run("FieldRead/"+s.Name+"/hyperpb-typed", func(b *testing.B) {
						b.ReportAllocs()
						var sum uint64
						for i := 0; i < b.N; i++ {
							sum += sess.ReadFieldsTyped(dec)
						}
						sinkU64 = sum
					})
					b.Run("FieldRead/"+s.Name+"/go-struct", func(b *testing.B) {
						b.ReportAllocs()
						var sum uint64
						for i := 0; i < b.N; i++ {
							sum += sess.ReadFieldsGoStruct(s.PBVal)
						}
						sinkU64 = sum
					})
					sess.Release()
				}
			}
		}

		// Paired ReadModifyWrite baselines on SmallEvent and LogEntry for direct comparison.
		if s.Name == "SmallEvent" {
			b.Run("ReadModifyWrite/SmallEvent/vtprotobuf", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(pbWire)))
				for i := 0; i < b.N; i++ {
					m := &pb.SmallEvent{}
					if err := m.UnmarshalVT(pbWire); err != nil {
						b.Fatal(err)
					}
					m.Page = "/checkout/confirmed"
					if m.Attrs == nil {
						m.Attrs = make(map[string]string)
					}
					m.Attrs["enriched_by"] = "edge-gateway-eu1"
					out, err := m.MarshalVT()
					if err != nil {
						b.Fatal(err)
					}
					sinkBytes = out
				}
			})
			b.Run("ReadModifyWrite/SmallEvent/protobuf", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(pbWire)))
				for i := 0; i < b.N; i++ {
					m := &pb.SmallEvent{}
					if err := proto.Unmarshal(pbWire, m); err != nil {
						b.Fatal(err)
					}
					m.Page = "/checkout/confirmed"
					if m.Attrs == nil {
						m.Attrs = make(map[string]string)
					}
					m.Attrs["enriched_by"] = "edge-gateway-eu1"
					out, err := proto.Marshal(m)
					if err != nil {
						b.Fatal(err)
					}
					sinkBytes = out
				}
			})
		}
		if s.Name == "LogEntry" {
			b.Run("ReadModifyWrite/LogEntry/vtprotobuf", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(pbWire)))
				for i := 0; i < b.N; i++ {
					m := &pb.LogEntry{}
					if err := m.UnmarshalVT(pbWire); err != nil {
						b.Fatal(err)
					}
					m.Service = "checkout-api-v2"
					if m.Fields == nil {
						m.Fields = make(map[string]string)
					}
					m.Fields["enriched_by"] = "edge-gateway-eu1"
					out, err := m.MarshalVT()
					if err != nil {
						b.Fatal(err)
					}
					sinkBytes = out
				}
			})
			b.Run("ReadModifyWrite/LogEntry/protobuf", func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(pbWire)))
				for i := 0; i < b.N; i++ {
					m := &pb.LogEntry{}
					if err := proto.Unmarshal(pbWire, m); err != nil {
						b.Fatal(err)
					}
					m.Service = "checkout-api-v2"
					if m.Fields == nil {
						m.Fields = make(map[string]string)
					}
					m.Fields["enriched_by"] = "edge-gateway-eu1"
					out, err := proto.Marshal(m)
					if err != nil {
						b.Fatal(err)
					}
					sinkBytes = out
				}
			})
		}
	}
}

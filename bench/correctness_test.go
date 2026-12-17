package bench_test

import (
	"bytes"
	"compress/gzip"
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/tillknuesting/golang-protobuf-json/internal/codecs"
)

// TestRoundTrip: decoded value must equal the original for every codec.
// JSON codecs: reflect.DeepEqual against the model/easymodel value.
// Protobuf + protojson: proto.Equal against the pb value.
func TestRoundTrip(t *testing.T) {
	for _, s := range codecs.Scenarios() {
		for _, c := range codecs.Codecs() {
			t.Run(s.Name+"/"+c.Name, func(t *testing.T) {
				data, err := c.Marshal(s)
				if err != nil {
					t.Fatalf("marshal: %v", err)
				}
				if len(data) == 0 {
					t.Fatal("empty encoding")
				}
				dec, err := c.Unmarshal(s, data)
				if err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				switch c.Format {
				case "protobuf", "protojson":
					if !proto.Equal(dec.(proto.Message), s.PBVal) {
						t.Fatalf("proto round-trip mismatch\n got: %v\nwant: %v", dec, s.PBVal)
					}
				default:
					want := s.JSONVal
					if c.Name == "easyjson" {
						want = s.EasyVal
					}
					if !reflect.DeepEqual(dec, want) {
						t.Fatalf("JSON round-trip mismatch\n got: %#v\nwant: %#v", dec, want)
					}
				}
			})
		}
	}
}

// TestProtobufInterop: official and vtprotobuf must read each other's bytes.
func TestProtobufInterop(t *testing.T) {
	for _, s := range codecs.Scenarios() {
		vtBytes, err := s.PBVal.(codecs.VTMessage).MarshalVT()
		if err != nil {
			t.Fatal(err)
		}
		intoOfficial := s.NewPBTarget()
		if err := proto.Unmarshal(vtBytes, intoOfficial); err != nil {
			t.Fatalf("%s: official cannot read vtprotobuf: %v", s.Name, err)
		}
		if !proto.Equal(intoOfficial, s.PBVal) {
			t.Fatalf("%s: vt->official mismatch", s.Name)
		}
		officialBytes, err := proto.Marshal(s.PBVal)
		if err != nil {
			t.Fatal(err)
		}
		intoVT := s.NewPBTarget().(codecs.VTMessage)
		if err := intoVT.UnmarshalVT(officialBytes); err != nil {
			t.Fatalf("%s: vtprotobuf cannot read official: %v", s.Name, err)
		}
		if !proto.Equal(intoVT, s.PBVal) {
			t.Fatalf("%s: official->vt mismatch", s.Name)
		}
	}
}

// TestReferenceCodecs: specialized Unmarshal-only codecs (e.g. hyperpb-go)
// must decode official Protobuf wire bytes into an equal proto.Message.
func TestReferenceCodecs(t *testing.T) {
	for _, s := range codecs.Scenarios() {
		data, err := proto.Marshal(s.PBVal)
		if err != nil {
			t.Fatal(err)
		}
		for _, rc := range codecs.ReferenceCodecs() {
			t.Run(s.Name+"/"+rc.Name, func(t *testing.T) {
				sess := rc.NewSession(s, data)
				dec, err := sess.Unmarshal(data)
				if err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if !proto.Equal(dec, s.PBVal) {
					t.Fatalf("proto mismatch\n got: %v\nwant: %v", dec, s.PBVal)
				}
				if sess.Release != nil {
					sess.Release()
				}
				if sess.MarshalFallback != nil {
					reWire, err := sess.MarshalFallback()
					if err != nil {
						t.Fatalf("marshal fallback: %v", err)
					}
					back := s.NewPBTarget()
					if err := proto.Unmarshal(reWire, back); err != nil {
						t.Fatalf("unmarshal fallback wire: %v", err)
					}
					if !proto.Equal(back, s.PBVal) {
						t.Fatalf("marshal fallback round-trip mismatch")
					}
				}
				if sess.MarshalDirect != nil {
					reWire, err := sess.MarshalDirect()
					if err != nil {
						t.Fatalf("marshal direct: %v", err)
					}
					back := s.NewPBTarget()
					if err := proto.Unmarshal(reWire, back); err != nil {
						t.Fatalf("unmarshal direct wire: %v", err)
					}
					if !proto.Equal(back, s.PBVal) {
						t.Fatalf("marshal direct round-trip mismatch")
					}
				}
				if sess.MarshalAppend != nil {
					reWire, err := sess.MarshalAppend(make([]byte, 0, len(data)+32))
					if err != nil {
						t.Fatalf("marshal append: %v", err)
					}
					back := s.NewPBTarget()
					if err := proto.Unmarshal(reWire, back); err != nil {
						t.Fatalf("unmarshal append wire: %v", err)
					}
					if !proto.Equal(back, s.PBVal) {
						t.Fatalf("marshal append round-trip mismatch")
					}
				}
				if sess.MutateAndMarshal != nil {
					dec2, err := sess.Unmarshal(data)
					if err != nil {
						t.Fatalf("unmarshal for mutate: %v", err)
					}
					mutWire, err := sess.MutateAndMarshal(dec2, nil)
					if err != nil {
						t.Fatalf("mutate+marshal: %v", err)
					}
					if sess.Release != nil {
						sess.Release()
					}
					back := s.NewPBTarget()
					if err := proto.Unmarshal(mutWire, back); err != nil {
						t.Fatalf("unmarshal mutated wire: %v", err)
					}
					if proto.Equal(back, s.PBVal) {
						t.Fatalf("mutated message unexpectedly equal to original")
					}
					if sess.MutateAndMarshalTyped != nil {
						dec3, err := sess.Unmarshal(data)
						if err != nil {
							t.Fatalf("unmarshal for typed mutate: %v", err)
						}
						typedWire, err := sess.MutateAndMarshalTyped(dec3, nil)
						if err != nil {
							t.Fatalf("typed mutate+marshal: %v", err)
						}
						if sess.Release != nil {
							sess.Release()
						}
						backTyped := s.NewPBTarget()
						if err := proto.Unmarshal(typedWire, backTyped); err != nil {
							t.Fatalf("unmarshal typed mutated wire: %v", err)
						}
						if !proto.Equal(back, backTyped) {
							t.Fatalf("Tier 3 typed mutation mismatch vs Tier 2 protoreflect\n got: %v\nwant: %v", backTyped, back)
						}
					}
				}
				if sess.ReadFieldsReflect != nil && sess.ReadFieldsGoStruct != nil {
					decR, err := sess.Unmarshal(data)
					if err != nil {
						t.Fatalf("unmarshal for field read: %v", err)
					}
					gotReflect := sess.ReadFieldsReflect(decR)
					wantGo := sess.ReadFieldsGoStruct(s.PBVal)
					if gotReflect != wantGo {
						t.Fatalf("ReadFieldsReflect checksum mismatch: got %d want %d", gotReflect, wantGo)
					}
					if sess.ReadFieldsTyped != nil {
						gotTyped := sess.ReadFieldsTyped(decR)
						if gotTyped != wantGo {
							t.Fatalf("ReadFieldsTyped checksum mismatch: got %d want %d", gotTyped, wantGo)
						}
					}
					if sess.Release != nil {
						sess.Release()
					}
				}
			})
		}
	}
}

func gzipLen(t *testing.T, data []byte) int {
	t.Helper()
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Len()
}

// TestWireSizes prints (go test -v) the raw + gzip wire sizes per format.
func TestWireSizes(t *testing.T) {
	byFormat := map[string]codecs.Codec{}
	for _, c := range codecs.Codecs() {
		if c.Name == "stdjson" || c.Name == "protobuf" || c.Name == "protojson" {
			byFormat[c.Name] = c
		}
	}
	for _, s := range codecs.Scenarios() {
		j, _ := byFormat["stdjson"].Marshal(s)
		p, _ := byFormat["protobuf"].Marshal(s)
		pj, _ := byFormat["protojson"].Marshal(s)
		t.Logf("%-12s json=%7d B (gzip %7d)  protobuf=%7d B (gzip %7d)  protojson=%7d B  proto/json=%.0f%%",
			s.Name, len(j), gzipLen(t, j), len(p), gzipLen(t, p), len(pj), 100*float64(len(p))/float64(len(j)))
	}
}

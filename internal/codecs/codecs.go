// Package codecs is the shared registry of scenarios x codecs used by the
// benchmarks (bench/), the correctness tests and cmd/report, so every
// number in the repo comes from one definition of "the same workload".
package codecs

import (
	stdjson "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"

	sonic "github.com/bytedance/sonic"
	goccy "github.com/goccy/go-json"
	"github.com/mailru/easyjson"
	segjson "github.com/segmentio/encoding/json"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/tillknuesting/golang-protobuf-json/gen/pb"
	"github.com/tillknuesting/golang-protobuf-json/internal/easymodel"
	"github.com/tillknuesting/golang-protobuf-json/internal/model"
)

// VTMessage is implemented by every vtprotobuf-generated message.
type VTMessage interface {
	proto.Message
	MarshalVT() ([]byte, error)
	MarshalToSizedBufferVT([]byte) (int, error)
	UnmarshalVT([]byte) error
	SizeVT() int
}

type Scenario struct {
	Name string
	Desc string

	JSONVal       any // populated *model.X
	NewJSONTarget func() any
	PBVal         proto.Message // populated *pb.X (same logical data)
	NewPBTarget   func() proto.Message
	EasyVal       any // populated *easymodel.X
	NewEasyTarget func() any
}

func Scenarios() []*Scenario {
	ev, ord, batch, tel, log := model.NewSmallEvent(), model.NewMediumOrder(), model.NewEventBatch(), model.NewTelemetry(), model.NewLogEntry()
	sc := []*Scenario{
		{Name: "SmallEvent", Desc: "single analytics/API event, 10 fields, 3-entry map",
			JSONVal: ev, NewJSONTarget: func() any { return &model.SmallEvent{} },
			PBVal: ev.ToPB(), NewPBTarget: func() proto.Message { return &pb.SmallEvent{} },
			NewEasyTarget: func() any { return &easymodel.SmallEvent{} }},
		{Name: "MediumOrder", Desc: "nested e-commerce order, 5 line items, maps+tags",
			JSONVal: ord, NewJSONTarget: func() any { return &model.MediumOrder{} },
			PBVal: ord.ToPB(), NewPBTarget: func() proto.Message { return &pb.MediumOrder{} },
			NewEasyTarget: func() any { return &easymodel.MediumOrder{} }},
		{Name: "LargeBatch", Desc: "500 x SmallEvent (list API / bulk import)",
			JSONVal: batch, NewJSONTarget: func() any { return &model.EventBatch{} },
			PBVal: batch.ToPB(), NewPBTarget: func() proto.Message { return &pb.EventBatch{} },
			NewEasyTarget: func() any { return &easymodel.EventBatch{} }},
		{Name: "Telemetry", Desc: "2000 float64 + 2000 int64 + 2000 float32 (IoT time series)",
			JSONVal: tel, NewJSONTarget: func() any { return &model.Telemetry{} },
			PBVal: tel.ToPB(), NewPBTarget: func() proto.Message { return &pb.Telemetry{} },
			NewEasyTarget: func() any { return &easymodel.Telemetry{} }},
		{Name: "LogEntry", Desc: "structured log: long strings, stack trace, 20-entry map",
			JSONVal: log, NewJSONTarget: func() any { return &model.LogEntry{} },
			PBVal: log.ToPB(), NewPBTarget: func() proto.Message { return &pb.LogEntry{} },
			NewEasyTarget: func() any { return &easymodel.LogEntry{} }},
	}
	for _, s := range sc {
		s.EasyVal = toEasy(s)
	}
	return sc
}

// toEasy builds the easymodel twin via one stdlib JSON round-trip (setup only).
func toEasy(s *Scenario) any {
	raw, err := stdjson.Marshal(s.JSONVal)
	if err != nil {
		panic(err)
	}
	out := s.NewEasyTarget()
	if err := stdjson.Unmarshal(raw, out); err != nil {
		panic(err)
	}
	return out
}

// Codec is one library under test. Unmarshal returns the decoded value so
// callers can sink it (anti-DCE) and verify equality.
type Codec struct {
	Name      string
	Format    string // "json" | "protobuf" | "protojson"
	Marshal   func(s *Scenario) ([]byte, error)
	Unmarshal func(s *Scenario, data []byte) (any, error)
}

// ReferenceSession holds reusable per-scenario state for a ReferenceCodec
// (such as a compiled hyperpb.MessageType and optional reusable Shared arena).
type ReferenceSession struct {
	// Unmarshal decodes wire bytes into a proto.Message valid until Release.
	Unmarshal func(data []byte) (proto.Message, error)
	// Release frees reusable arena memory after reading the decoded message
	// (nil for heap-allocated codecs).
	Release func()
	// MarshalFallback optionally marshals a pre-decoded message via proto.Marshal
	// (measures generic reflection fallback on stock hyperpb v0.1.3, or single-pass
	// Marshal on the tillknuesting/hyperpb-go fork).
	MarshalFallback func() ([]byte, error)
	// MarshalDirect optionally calls (*hyperpb.Message).Marshal() directly when
	// built against tillknuesting/hyperpb-go (nil on upstream v0.1.3).
	MarshalDirect func() ([]byte, error)
	// MarshalAppend optionally calls (*hyperpb.Message).MarshalAppend(dst) when
	// built against tillknuesting/hyperpb-go (nil on upstream v0.1.3).
	MarshalAppend func(dst []byte) ([]byte, error)
	// MutateAndMarshal optionally mutates a freshly unmarshaled message (Tier 2
	// protoreflect read-modify-write) and marshals it into dst when built against
	// tillknuesting/hyperpb-go (nil on upstream v0.1.3 or unsupported scenarios).
	MutateAndMarshal func(m proto.Message, dst []byte) ([]byte, error)
	// MutateAndMarshalTyped optionally performs the exact same mutation + marshal
	// using Tier 3 zero-reflection typed field handles (MustBind[S]) when built
	// with -tags=hyperpbrw against tillknuesting/hyperpb-go.
	MutateAndMarshalTyped func(m proto.Message, dst []byte) ([]byte, error)
	// ReadFieldsReflect reads a fixed set of fields + 1 map entry via Tier 2
	// protoreflect and returns a checksum (works on both upstream and fork).
	ReadFieldsReflect func(m proto.Message) uint64
	// ReadFieldsTyped reads the exact same fields + map entry via Tier 3 typed
	// field handles (MustBind[S]) when built with -tags=hyperpbrw.
	ReadFieldsTyped func(m proto.Message) uint64
	// ReadFieldsGoStruct reads the exact same fields + map entry from a standard
	// generated *pb.X Go struct (baseline for FieldRead).
	ReadFieldsGoStruct func(m proto.Message) uint64
}

// ReferenceCodec describes an Unmarshal-focused / read-only codec (such as
// buf.build/go/hyperpb) that does not implement symmetric typed-struct
// Marshal+Unmarshal round-trips, benchmarked alongside standard codecs as a
// reference point.
type ReferenceCodec struct {
	Name       string
	Format     string
	Note       string
	NewSession func(s *Scenario, wire []byte) ReferenceSession
}

func jsonCodec(name string,
	marshal func(any) ([]byte, error),
	unmarshal func([]byte, any) error) Codec {
	return Codec{Name: name, Format: "json",
		Marshal: func(s *Scenario) ([]byte, error) { return marshal(s.JSONVal) },
		Unmarshal: func(s *Scenario, data []byte) (any, error) {
			out := s.NewJSONTarget()
			return out, unmarshal(data, out)
		}}
}

func Codecs() []Codec {
	return []Codec{
		jsonCodec("stdjson", stdjson.Marshal, stdjson.Unmarshal),
		jsonCodec("jsonv2", func(v any) ([]byte, error) { return jsonv2.Marshal(v) },
			func(b []byte, v any) error { return jsonv2.Unmarshal(b, v) }),
		jsonCodec("goccy", goccy.Marshal, goccy.Unmarshal),
		jsonCodec("sonic", sonic.Marshal, sonic.Unmarshal),
		jsonCodec("segmentio", segjson.Marshal, segjson.Unmarshal),
		{Name: "easyjson", Format: "json",
			Marshal: func(s *Scenario) ([]byte, error) {
				m, ok := s.EasyVal.(easyjson.Marshaler)
				if !ok {
					return nil, fmt.Errorf("%T is not easyjson.Marshaler", s.EasyVal)
				}
				return easyjson.Marshal(m)
			},
			Unmarshal: func(s *Scenario, data []byte) (any, error) {
				out := s.NewEasyTarget()
				u, ok := out.(easyjson.Unmarshaler)
				if !ok {
					return nil, fmt.Errorf("%T is not easyjson.Unmarshaler", out)
				}
				return out, easyjson.Unmarshal(data, u)
			}},
		{Name: "protobuf", Format: "protobuf",
			Marshal: func(s *Scenario) ([]byte, error) { return proto.Marshal(s.PBVal) },
			Unmarshal: func(s *Scenario, data []byte) (any, error) {
				out := s.NewPBTarget()
				return out, proto.Unmarshal(data, out)
			}},
		{Name: "vtprotobuf", Format: "protobuf",
			Marshal: func(s *Scenario) ([]byte, error) { return s.PBVal.(VTMessage).MarshalVT() },
			Unmarshal: func(s *Scenario, data []byte) (any, error) {
				out := s.NewPBTarget().(VTMessage)
				return out, out.UnmarshalVT(data)
			}},
		{Name: "protojson", Format: "protojson",
			Marshal: func(s *Scenario) ([]byte, error) { return protojson.Marshal(s.PBVal) },
			Unmarshal: func(s *Scenario, data []byte) (any, error) {
				out := s.NewPBTarget()
				return out, protojson.Unmarshal(data, out)
			}},
	}
}

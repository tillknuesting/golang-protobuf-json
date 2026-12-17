//go:build amd64 || arm64

package codecs

import (
	"sort"

	"buf.build/go/hyperpb"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/tillknuesting/golang-protobuf-json/gen/pb"
)

// fastHyperMarshaler is implemented by *hyperpb.Message in the
// tillknuesting/hyperpb-go read/write fork (not in upstream v0.1.3).
type fastHyperMarshaler interface {
	Marshal() ([]byte, error)
	MarshalAppend(dst []byte) ([]byte, error)
}

func firstLogFieldKey(s *Scenario) string {
	le := s.PBVal.(*pb.LogEntry)
	keys := make([]string, 0, len(le.Fields))
	for k := range le.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0]
}

func makeReadFieldsReflect(s *Scenario, ty *hyperpb.MessageType) func(proto.Message) uint64 {
	fds := ty.Descriptor().Fields()
	switch s.Name {
	case "SmallEvent":
		fdID := fds.ByName("id")
		fdType := fds.ByName("type")
		fdUserID := fds.ByName("user_id")
		fdIsBot := fds.ByName("is_bot")
		fdPage := fds.ByName("page")
		fdAttrs := fds.ByName("attrs")
		kRegion := protoreflect.ValueOfString("region").MapKey()
		return func(msg proto.Message) uint64 {
			hm := msg.(*hyperpb.Message)
			var sum uint64
			sum += hm.Get(fdID).Uint()
			sum += uint64(hm.Get(fdType).Enum())
			sum += hm.Get(fdUserID).Uint()
			if hm.Get(fdIsBot).Bool() {
				sum++
			}
			sum += uint64(len(hm.Get(fdPage).String()))
			sum += uint64(len(hm.Get(fdAttrs).Map().Get(kRegion).String()))
			return sum
		}
	case "LogEntry":
		fdTs := fds.ByName("ts_unix_ms")
		fdLevel := fds.ByName("level")
		fdSvc := fds.ByName("service")
		fdTrace := fds.ByName("trace_id")
		fdTags := fds.ByName("tags")
		fdFields := fds.ByName("fields")
		kFirst := protoreflect.ValueOfString(firstLogFieldKey(s)).MapKey()
		return func(msg proto.Message) uint64 {
			hm := msg.(*hyperpb.Message)
			var sum uint64
			sum += uint64(hm.Get(fdTs).Int())
			sum += uint64(len(hm.Get(fdLevel).String()))
			sum += uint64(len(hm.Get(fdSvc).String()))
			sum += uint64(len(hm.Get(fdTrace).String()))
			sum += uint64(hm.Get(fdTags).List().Len())
			sum += uint64(len(hm.Get(fdFields).Map().Get(kFirst).String()))
			return sum
		}
	default:
		return nil
	}
}

func makeReadFieldsGoStruct(s *Scenario) func(proto.Message) uint64 {
	switch s.Name {
	case "SmallEvent":
		return func(msg proto.Message) uint64 {
			m := msg.(*pb.SmallEvent)
			var sum uint64
			sum += m.Id
			sum += uint64(m.Type)
			sum += m.UserId
			if m.IsBot {
				sum++
			}
			sum += uint64(len(m.Page))
			sum += uint64(len(m.Attrs["region"]))
			return sum
		}
	case "LogEntry":
		kFirst := firstLogFieldKey(s)
		return func(msg proto.Message) uint64 {
			m := msg.(*pb.LogEntry)
			var sum uint64
			sum += uint64(m.TsUnixMs)
			sum += uint64(len(m.Level))
			sum += uint64(len(m.Service))
			sum += uint64(len(m.TraceId))
			sum += uint64(len(m.Tags))
			sum += uint64(len(m.Fields[kFirst]))
			return sum
		}
	default:
		return nil
	}
}

func makeMutateAndMarshal(s *Scenario, ty *hyperpb.MessageType) func(proto.Message, []byte) ([]byte, error) {
	fds := ty.Descriptor().Fields()
	kEnriched := protoreflect.ValueOfString("enriched_by").MapKey()
	vEnriched := protoreflect.ValueOfString("edge-gateway-eu1")

	switch s.Name {
	case "SmallEvent":
		fdPage := fds.ByName("page")
		fdAttrs := fds.ByName("attrs")
		vPage := protoreflect.ValueOfString("/checkout/confirmed")
		return func(msg proto.Message, dst []byte) ([]byte, error) {
			hm := msg.(*hyperpb.Message)
			hm.Set(fdPage, vPage)
			hm.Mutable(fdAttrs).Map().Set(kEnriched, vEnriched)
			if fm, ok := any(hm).(fastHyperMarshaler); ok {
				return fm.MarshalAppend(dst)
			}
			return proto.Marshal(hm)
		}
	case "LogEntry":
		fdSvc := fds.ByName("service")
		fdFields := fds.ByName("fields")
		vSvc := protoreflect.ValueOfString("checkout-api-v2")
		return func(msg proto.Message, dst []byte) ([]byte, error) {
			hm := msg.(*hyperpb.Message)
			hm.Set(fdSvc, vSvc)
			hm.Mutable(fdFields).Map().Set(kEnriched, vEnriched)
			if fm, ok := any(hm).(fastHyperMarshaler); ok {
				return fm.MarshalAppend(dst)
			}
			return proto.Marshal(hm)
		}
	default:
		return nil
	}
}

// ReferenceCodecs returns specialized dynamic Protobuf reference codecs:
// buf.build/go/hyperpb in both safe-default and reused-arena+zero-copy modes.
// When built against the tillknuesting/hyperpb-go fork, fast Marshal,
// MarshalAppend, and Tier 2 Read-Modify-Write hooks are automatically enabled.
func ReferenceCodecs() []ReferenceCodec {
	return []ReferenceCodec{
		{
			Name:   "hyperpb",
			Format: "protobuf",
			Note:   "dynamic TDP VM (safe default: fresh alloc, no aliasing, UTF-8 validated)",
			NewSession: func(s *Scenario, wire []byte) ReferenceSession {
				ty := hyperpb.CompileMessageDescriptor(s.PBVal.ProtoReflect().Descriptor())
				sample := hyperpb.NewMessage(ty)
				if err := sample.Unmarshal(wire); err != nil {
					panic(err)
				}
				sess := ReferenceSession{
					Unmarshal: func(data []byte) (proto.Message, error) {
						m := hyperpb.NewMessage(ty)
						if err := m.Unmarshal(data); err != nil {
							return nil, err
						}
						return m, nil
					},
					MarshalFallback: func() ([]byte, error) {
						return proto.Marshal(sample)
					},
				}
				if fm, ok := any(sample).(fastHyperMarshaler); ok {
					sess.MarshalDirect = fm.Marshal
					sess.MarshalAppend = fm.MarshalAppend
					sess.MutateAndMarshal = makeMutateAndMarshal(s, ty)
					sess.MutateAndMarshalTyped = makeMutateAndMarshalTyped(s, ty)
				}
				sess.ReadFieldsReflect = makeReadFieldsReflect(s, ty)
				sess.ReadFieldsTyped = makeReadFieldsTyped(s, ty)
				sess.ReadFieldsGoStruct = makeReadFieldsGoStruct(s)
				return sess
			},
		},
		{
			Name:   "hyperpb-arena",
			Format: "protobuf",
			Note:   "dynamic TDP VM (reused Shared arena + WithAllowAlias zero-copy, UTF-8 validated)",
			NewSession: func(s *Scenario, wire []byte) ReferenceSession {
				ty := hyperpb.CompileMessageDescriptor(s.PBVal.ProtoReflect().Descriptor())
				sample := hyperpb.NewMessage(ty)
				if err := sample.Unmarshal(wire); err != nil {
					panic(err)
				}
				shared := new(hyperpb.Shared)
				optAlias := hyperpb.WithAllowAlias(true)
				sess := ReferenceSession{
					Unmarshal: func(data []byte) (proto.Message, error) {
						m := shared.NewMessage(ty)
						if err := m.Unmarshal(data, optAlias); err != nil {
							return nil, err
						}
						return m, nil
					},
					Release: func() {
						shared.Free()
					},
				}
				if fm, ok := any(sample).(fastHyperMarshaler); ok {
					sess.MarshalDirect = fm.Marshal
					sess.MarshalAppend = fm.MarshalAppend
					sess.MutateAndMarshal = makeMutateAndMarshal(s, ty)
					sess.MutateAndMarshalTyped = makeMutateAndMarshalTyped(s, ty)
				}
				sess.ReadFieldsReflect = makeReadFieldsReflect(s, ty)
				sess.ReadFieldsTyped = makeReadFieldsTyped(s, ty)
				sess.ReadFieldsGoStruct = makeReadFieldsGoStruct(s)
				return sess
			},
		},
	}
}

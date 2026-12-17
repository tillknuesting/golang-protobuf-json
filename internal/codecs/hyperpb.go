//go:build amd64 || arm64

package codecs

import (
	"buf.build/go/hyperpb"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// fastHyperMarshaler is implemented by *hyperpb.Message in the
// tillknuesting/hyperpb-go read/write fork (not in upstream v0.1.3).
type fastHyperMarshaler interface {
	Marshal() ([]byte, error)
	MarshalAppend(dst []byte) ([]byte, error)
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
				}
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
				}
				return sess
			},
		},
	}
}

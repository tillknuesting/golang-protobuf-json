//go:build amd64 || arm64

package codecs

import (
	"buf.build/go/hyperpb"
	"google.golang.org/protobuf/proto"
)

// ReferenceCodecs returns specialized read-only / Unmarshal-only reference
// codecs: buf.build/go/hyperpb in both safe-default and reused-arena+zero-copy
// modes. (Experimental online PGO Recompile is excluded because hyperpb v0.1.3
// fails proto.Equal on repeated string fields by prepending zero-value entries.)
func ReferenceCodecs() []ReferenceCodec {
	return []ReferenceCodec{
		{
			Name:   "hyperpb",
			Format: "protobuf",
			Note:   "read-only dynamic TDP VM (safe default: fresh alloc, no aliasing, UTF-8 validated)",
			NewSession: func(s *Scenario, wire []byte) ReferenceSession {
				ty := hyperpb.CompileMessageDescriptor(s.PBVal.ProtoReflect().Descriptor())
				sample := hyperpb.NewMessage(ty)
				if err := sample.Unmarshal(wire); err != nil {
					panic(err)
				}
				return ReferenceSession{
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
			},
		},
		{
			Name:   "hyperpb-arena",
			Format: "protobuf",
			Note:   "read-only dynamic TDP VM (reused Shared arena + WithAllowAlias zero-copy, UTF-8 validated)",
			NewSession: func(s *Scenario, wire []byte) ReferenceSession {
				ty := hyperpb.CompileMessageDescriptor(s.PBVal.ProtoReflect().Descriptor())
				shared := new(hyperpb.Shared)
				optAlias := hyperpb.WithAllowAlias(true)
				return ReferenceSession{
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
			},
		},
	}
}

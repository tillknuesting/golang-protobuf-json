//go:build (amd64 || arm64) && !hyperpbrw

package codecs

import (
	"buf.build/go/hyperpb"
	"google.golang.org/protobuf/proto"
)

func makeMutateAndMarshalTyped(*Scenario, *hyperpb.MessageType) func(proto.Message, []byte) ([]byte, error) {
	return nil
}

func makeReadFieldsTyped(*Scenario, *hyperpb.MessageType) func(proto.Message) uint64 {
	return nil
}

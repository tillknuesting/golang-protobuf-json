//go:build (amd64 || arm64) && hyperpbrw

package codecs

import (
	"buf.build/go/hyperpb"
	"google.golang.org/protobuf/proto"

	pb "github.com/tillknuesting/golang-protobuf-json/gen/pb"
)

type smallEventHandles struct {
	ID     hyperpb.ScalarField[uint64]
	Type   hyperpb.ScalarField[pb.EventType]
	UserID hyperpb.ScalarField[uint64]
	IsBot  hyperpb.BoolField
	Page   hyperpb.StringField
	Attrs  hyperpb.StringStringMapField
}

type logEntryHandles struct {
	TsUnixMs hyperpb.ScalarField[int64]
	Level    hyperpb.StringField
	Service  hyperpb.StringField
	TraceID  hyperpb.StringField
	Tags     hyperpb.StringListField
	Fields   hyperpb.StringStringMapField
}

func makeMutateAndMarshalTyped(s *Scenario, ty *hyperpb.MessageType) func(proto.Message, []byte) ([]byte, error) {
	switch s.Name {
	case "SmallEvent":
		f := hyperpb.MustBind[smallEventHandles](ty)
		return func(msg proto.Message, dst []byte) ([]byte, error) {
			hm := msg.(*hyperpb.Message)
			f.Page.Set(hm, "/checkout/confirmed")
			f.Attrs.Set(hm, "enriched_by", "edge-gateway-eu1")
			return hm.MarshalAppend(dst)
		}
	case "LogEntry":
		f := hyperpb.MustBind[logEntryHandles](ty)
		return func(msg proto.Message, dst []byte) ([]byte, error) {
			hm := msg.(*hyperpb.Message)
			f.Service.Set(hm, "checkout-api-v2")
			f.Fields.Set(hm, "enriched_by", "edge-gateway-eu1")
			return hm.MarshalAppend(dst)
		}
	default:
		return nil
	}
}

func makeReadFieldsTyped(s *Scenario, ty *hyperpb.MessageType) func(proto.Message) uint64 {
	switch s.Name {
	case "SmallEvent":
		f := hyperpb.MustBind[smallEventHandles](ty)
		return func(msg proto.Message) uint64 {
			hm := msg.(*hyperpb.Message)
			var sum uint64
			sum += f.ID.Get(hm)
			sum += uint64(f.Type.Get(hm))
			sum += f.UserID.Get(hm)
			if f.IsBot.Get(hm) {
				sum++
			}
			sum += uint64(len(f.Page.Get(hm)))
			v, _ := f.Attrs.Get(hm, "region")
			sum += uint64(len(v))
			return sum
		}
	case "LogEntry":
		f := hyperpb.MustBind[logEntryHandles](ty)
		kFirst := firstLogFieldKey(s)
		return func(msg proto.Message) uint64 {
			hm := msg.(*hyperpb.Message)
			var sum uint64
			sum += uint64(f.TsUnixMs.Get(hm))
			sum += uint64(len(f.Level.Get(hm)))
			sum += uint64(len(f.Service.Get(hm)))
			sum += uint64(len(f.TraceID.Get(hm)))
			sum += uint64(f.Tags.Len(hm))
			v, _ := f.Fields.Get(hm, kFirst)
			sum += uint64(len(v))
			return sum
		}
	default:
		return nil
	}
}

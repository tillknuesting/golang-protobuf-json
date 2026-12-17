package icache_test

import (
	stdjson "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"math/rand"
	"testing"

	"buf.build/go/hyperpb"
	sonic "github.com/bytedance/sonic"
	goccy "github.com/goccy/go-json"
	"github.com/mailru/easyjson"
	segjson "github.com/segmentio/encoding/json"
	"google.golang.org/protobuf/proto"

	"github.com/tillknuesting/golang-protobuf-json/icache/gen/easymodel"
	"github.com/tillknuesting/golang-protobuf-json/icache/gen/model"
	"github.com/tillknuesting/golang-protobuf-json/icache/gen/pb"
)

type fastHyperMarshaler interface {
	Marshal() ([]byte, error)
	MarshalAppend(dst []byte) ([]byte, error)
}

var (
	allPBMsg       = pb.AllSampleMessages()
	allPBNew       = pb.AllNewFactories()
	allJSONMsg     = model.AllSampleMessages()
	allJSONNew     = model.AllNewFactories()
	allEasyMsg     = easymodel.AllSampleMessages()
	allEasyNew     = easymodel.AllNewFactories()
	allHyperTypes  []*hyperpb.MessageType
	allHyperSample []*hyperpb.Message
	allPBWires     [][]byte
	allJSONWires   [][]byte
	hasHyperFastM  bool

	sinkBytes []byte
	sinkAny   any
)

func init() {
	n := len(allPBMsg)
	allPBWires = make([][]byte, n)
	allJSONWires = make([][]byte, n)
	allHyperTypes = make([]*hyperpb.MessageType, n)
	allHyperSample = make([]*hyperpb.Message, n)

	for i := range n {
		pbWire, err := proto.Marshal(allPBMsg[i])
		if err != nil {
			panic(err)
		}
		allPBWires[i] = pbWire

		// Warm up protobuf & vtprotobuf decoders + hyperpb compiled types.
		dstPB := allPBNew[i]()
		if err := proto.Unmarshal(pbWire, dstPB); err != nil {
			panic(err)
		}
		if err := dstPB.UnmarshalVT(pbWire); err != nil {
			panic(err)
		}
		ht := hyperpb.CompileMessageDescriptor(allPBMsg[i].ProtoReflect().Descriptor())
		allHyperTypes[i] = ht
		hm := hyperpb.NewMessage(ht)
		if err := hm.Unmarshal(pbWire); err != nil {
			panic(err)
		}
		allHyperSample[i] = hm
		if i == 0 {
			_, hasHyperFastM = any(hm).(fastHyperMarshaler)
		}

		// Warm up every JSON codec's reflection/JIT type caches across all 512 types.
		jWire, err := stdjson.Marshal(allJSONMsg[i])
		if err != nil {
			panic(err)
		}
		allJSONWires[i] = jWire

		for _, fn := range []func(any) ([]byte, error){
			func(v any) ([]byte, error) { return jsonv2.Marshal(v) },
			goccy.Marshal,
			sonic.Marshal,
			segjson.Marshal,
		} {
			if _, err := fn(allJSONMsg[i]); err != nil {
				panic(err)
			}
		}
		for _, fn := range []func([]byte, any) error{
			stdjson.Unmarshal,
			func(b []byte, v any) error { return jsonv2.Unmarshal(b, v) },
			goccy.Unmarshal,
			sonic.Unmarshal,
			segjson.Unmarshal,
		} {
			if err := fn(jWire, allJSONNew[i]()); err != nil {
				panic(err)
			}
		}
		if _, err := easyjson.Marshal(allEasyMsg[i]); err != nil {
			panic(err)
		}
		if err := easyjson.Unmarshal(jWire, allEasyNew[i]()); err != nil {
			panic(err)
		}
	}
}

func makeOrder(n int) []int {
	const seqLen = 4096
	rng := rand.New(rand.NewSource(42))
	order := make([]int, seqLen)
	if n == 1 {
		return order
	}
	perm := make([]int, n)
	for i := range perm {
		perm[i] = i
	}
	pos := 0
	for pos < seqLen {
		rng.Shuffle(n, func(i, j int) { perm[i], perm[j] = perm[j], perm[i] })
		for _, idx := range perm {
			if pos >= seqLen {
				break
			}
			order[pos] = idx
			pos++
		}
	}
	return order
}

var workingSets = []int{1, 8, 16, 32, 64, 128, 256, 512}

func BenchmarkICacheMarshal(b *testing.B) {
	const mask = 4096 - 1
	for _, n := range workingSets {
		order := makeOrder(n)

		b.Run(fmt.Sprintf("N=%03d/stdjson", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := stdjson.Marshal(allJSONMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/jsonv2", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := jsonv2.Marshal(allJSONMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/goccy", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := goccy.Marshal(allJSONMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/sonic", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := sonic.Marshal(allJSONMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/segmentio", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := segjson.Marshal(allJSONMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/easyjson", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := easyjson.Marshal(allEasyMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/protobuf", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := proto.Marshal(allPBMsg[order[i&mask]])
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		b.Run(fmt.Sprintf("N=%03d/vtprotobuf", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := allPBMsg[order[i&mask]].MarshalVT()
				if err != nil {
					b.Fatal(err)
				}
				sinkBytes = out
			}
		})
		if hasHyperFastM {
			b.Run(fmt.Sprintf("N=%03d/hyperpb-rw", n), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					fm := any(allHyperSample[order[i&mask]]).(fastHyperMarshaler)
					out, err := fm.Marshal()
					if err != nil {
						b.Fatal(err)
					}
					sinkBytes = out
				}
			})
			b.Run(fmt.Sprintf("N=%03d/hyperpb-rw-append", n), func(b *testing.B) {
				b.ReportAllocs()
				buf := make([]byte, 0, 512)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					fm := any(allHyperSample[order[i&mask]]).(fastHyperMarshaler)
					out, err := fm.MarshalAppend(buf[:0])
					if err != nil {
						b.Fatal(err)
					}
					buf = out
					sinkBytes = out
				}
			})
		}
	}
}

func BenchmarkICacheUnmarshal(b *testing.B) {
	const mask = 4096 - 1
	for _, n := range workingSets {
		order := makeOrder(n)

		b.Run(fmt.Sprintf("N=%03d/stdjson", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allJSONNew[idx]()
				if err := stdjson.Unmarshal(allJSONWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/jsonv2", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allJSONNew[idx]()
				if err := jsonv2.Unmarshal(allJSONWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/goccy", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allJSONNew[idx]()
				if err := goccy.Unmarshal(allJSONWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/sonic", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allJSONNew[idx]()
				if err := sonic.Unmarshal(allJSONWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/segmentio", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allJSONNew[idx]()
				if err := segjson.Unmarshal(allJSONWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/easyjson", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allEasyNew[idx]()
				if err := easyjson.Unmarshal(allJSONWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/protobuf", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allPBNew[idx]()
				if err := proto.Unmarshal(allPBWires[idx], dst); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/vtprotobuf", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				dst := allPBNew[idx]()
				if err := dst.UnmarshalVT(allPBWires[idx]); err != nil {
					b.Fatal(err)
				}
				sinkAny = dst
			}
		})
		b.Run(fmt.Sprintf("N=%03d/hyperpb", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				m := hyperpb.NewMessage(allHyperTypes[idx])
				if err := m.Unmarshal(allPBWires[idx]); err != nil {
					b.Fatal(err)
				}
				sinkAny = m
			}
		})
		b.Run(fmt.Sprintf("N=%03d/hyperpb-arena", n), func(b *testing.B) {
			b.ReportAllocs()
			shared := new(hyperpb.Shared)
			opt := hyperpb.WithAllowAlias(true)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := order[i&mask]
				m := shared.NewMessage(allHyperTypes[idx])
				if err := m.Unmarshal(allPBWires[idx], opt); err != nil {
					b.Fatal(err)
				}
				sinkAny = m
				shared.Free()
			}
			sinkAny = nil
		})
	}
}

// Command gen generates 512 distinct message types (Msg000..Msg511) across
// three isolated packages for L1i/L2 instruction-cache thrashing benchmarks:
//   - gen/pb:        official protoc-gen-go + vtprotobuf generated code
//   - gen/model:     plain Go structs (for stdjson, jsonv2, goccy, sonic, segmentio)
//   - gen/easymodel: isolated structs with easyjson generated Marshal/Unmarshal
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

const numMessages = 512

func strPtr(s string) *string                                                                   { return &s }
func int32Ptr(v int32) *int32                                                                   { return &v }
func boolPtr(b bool) *bool                                                                      { return &b }
func labelPtr(l descriptorpb.FieldDescriptorProto_Label) *descriptorpb.FieldDescriptorProto_Label { return &l }
func typePtr(t descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto_Type    { return &t }

func findTool(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if out, err := exec.Command("go", "env", "GOPATH").Output(); err == nil {
		cand := filepath.Join(strings.TrimSpace(string(out)), "bin", name)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	panic(fmt.Sprintf("%s not found on PATH or in GOPATH/bin", name))
}

func buildFileDesc() *descriptorpb.FileDescriptorProto {
	fd := &descriptorpb.FileDescriptorProto{
		Name:    strPtr("many.proto"),
		Package: strPtr("many.v1"),
		Syntax:  strPtr("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: strPtr("github.com/tillknuesting/golang-protobuf-json/icache/gen/pb;pb"),
		},
	}

	for i := 0; i < numMessages; i++ {
		msgName := fmt.Sprintf("Msg%03d", i)
		mapEntryName := "AttrsEntry"
		mapEntryFull := fmt.Sprintf(".many.v1.%s.%s", msgName, mapEntryName)

		msg := &descriptorpb.DescriptorProto{
			Name: strPtr(msgName),
			NestedType: []*descriptorpb.DescriptorProto{
				{
					Name:    strPtr(mapEntryName),
					Options: &descriptorpb.MessageOptions{MapEntry: boolPtr(true)},
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: strPtr("key"), Number: int32Ptr(1), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("key")},
						{Name: strPtr("value"), Number: int32Ptr(2), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("value")},
					},
				},
			},
			Field: []*descriptorpb.FieldDescriptorProto{
				{Name: strPtr("id"), Number: int32Ptr(1), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_UINT64), JsonName: strPtr("id")},
				{Name: strPtr("ts_ms"), Number: int32Ptr(2), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_INT64), JsonName: strPtr("tsMs")},
				{Name: strPtr("user_id"), Number: int32Ptr(3), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_UINT64), JsonName: strPtr("userId")},
				{Name: strPtr("code"), Number: int32Ptr(4), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_INT32), JsonName: strPtr("code")},
				{Name: strPtr("session_id"), Number: int32Ptr(5), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("sessionId")},
				{Name: strPtr("page"), Number: int32Ptr(6), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("page")},
				{Name: strPtr("referrer"), Number: int32Ptr(7), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("referrer")},
				{Name: strPtr("is_bot"), Number: int32Ptr(8), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_BOOL), JsonName: strPtr("isBot")},
				{Name: strPtr("value"), Number: int32Ptr(9), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_DOUBLE), JsonName: strPtr("value")},
				{Name: strPtr("attrs"), Number: int32Ptr(10), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_MESSAGE), TypeName: strPtr(mapEntryFull), JsonName: strPtr("attrs")},
				{Name: strPtr("tags"), Number: int32Ptr(11), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("tags")},
				{Name: strPtr("extra"), Number: int32Ptr(12 + int32(i%4)), Label: labelPtr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typePtr(descriptorpb.FieldDescriptorProto_TYPE_STRING), JsonName: strPtr("extra")},
			},
		}
		fd.MessageType = append(fd.MessageType, msg)
	}
	return fd
}

func runPlugin(pluginPath, param string, fd *descriptorpb.FileDescriptorProto, outDir string) {
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{fd.GetName()},
		Parameter:      strPtr(param),
		ProtoFile:      []*descriptorpb.FileDescriptorProto{fd},
	}
	in, err := proto.Marshal(req)
	if err != nil {
		panic(err)
	}
	cmd := exec.Command(pluginPath)
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s stderr: %s\n", pluginPath, stderr.String())
		panic(err)
	}
	var resp pluginpb.CodeGeneratorResponse
	if err := proto.Unmarshal(stdout.Bytes(), &resp); err != nil {
		panic(err)
	}
	if resp.Error != nil {
		panic(*resp.Error)
	}
	for _, f := range resp.File {
		dst := filepath.Join(outDir, filepath.Base(f.GetName()))
		if err := os.WriteFile(dst, []byte(f.GetContent()), 0o644); err != nil {
			panic(err)
		}
		fmt.Printf("wrote %s (%d bytes)\n", dst, len(f.GetContent()))
	}
}

func generatePBHarness(outDir string) {
	var buf bytes.Buffer
	buf.WriteString("package pb\n\nimport \"google.golang.org/protobuf/proto\"\n\n")
	buf.WriteString("type VTMessage interface {\n\tproto.Message\n\tMarshalVT() ([]byte, error)\n\tUnmarshalVT([]byte) error\n\tSizeVT() int\n}\n\n")
	buf.WriteString("func AllSampleMessages() []VTMessage {\n\treturn []VTMessage{\n")
	for i := 0; i < numMessages; i++ {
		fmt.Fprintf(&buf, "\t\t&Msg%03d{Id: %d, TsMs: 1700000000%03d, UserId: %d, Code: %d, SessionId: \"sess-9f8e7d6c-%03d\", Page: \"/products/item-%03d/details\", Referrer: \"https://example.com/search?q=proto\", IsBot: %v, Value: 42.5, Attrs: map[string]string{\"env\": \"prod\", \"region\": \"eu-central-1\", \"tier\": \"gold\"}, Tags: []string{\"web\", \"v2\", \"mobile\"}, Extra: \"payload-extra-%03d\"},\n",
			i, 10000+i, i, 900000+i, 200+i%5, i, i, i%2 == 0, i)
	}
	buf.WriteString("\t}\n}\n\n")
	buf.WriteString("func AllNewFactories() []func() VTMessage {\n\treturn []func() VTMessage{\n")
	for i := 0; i < numMessages; i++ {
		fmt.Fprintf(&buf, "\t\tfunc() VTMessage { return &Msg%03d{} },\n", i)
	}
	buf.WriteString("\t}\n}\n")
	dst := filepath.Join(outDir, "harness.go")
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", dst, buf.Len())
}

func generateJSONModels(outDir, pkg string, easyTag bool) string {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		panic(err)
	}
	var types bytes.Buffer
	fmt.Fprintf(&types, "package %s\n\n", pkg)
	for i := 0; i < numMessages; i++ {
		if easyTag {
			types.WriteString("//easyjson:json\n")
		}
		fmt.Fprintf(&types, "type Msg%03d struct {\n", i)
		types.WriteString("\tId        uint64            `json:\"id\"`\n")
		types.WriteString("\tTsMs      int64             `json:\"ts_ms\"`\n")
		types.WriteString("\tUserId    uint64            `json:\"user_id\"`\n")
		types.WriteString("\tCode      int32             `json:\"code\"`\n")
		types.WriteString("\tSessionId string            `json:\"session_id\"`\n")
		types.WriteString("\tPage      string            `json:\"page\"`\n")
		types.WriteString("\tReferrer  string            `json:\"referrer\"`\n")
		types.WriteString("\tIsBot     bool              `json:\"is_bot\"`\n")
		types.WriteString("\tValue     float64           `json:\"value\"`\n")
		types.WriteString("\tAttrs     map[string]string `json:\"attrs\"`\n")
		types.WriteString("\tTags      []string          `json:\"tags\"`\n")
		types.WriteString("\tExtra     string            `json:\"extra\"`\n")
		types.WriteString("}\n\n")
	}
	typesPath := filepath.Join(outDir, "types.go")
	if err := os.WriteFile(typesPath, types.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", typesPath, types.Len())

	var h bytes.Buffer
	fmt.Fprintf(&h, "package %s\n\n", pkg)
	if easyTag {
		h.WriteString("import \"github.com/mailru/easyjson\"\n\n")
		h.WriteString("type EasyMessage interface {\n\teasyjson.Marshaler\n\teasyjson.Unmarshaler\n}\n\n")
		h.WriteString("func AllSampleMessages() []EasyMessage {\n\treturn []EasyMessage{\n")
	} else {
		h.WriteString("func AllSampleMessages() []any {\n\treturn []any{\n")
	}
	for i := 0; i < numMessages; i++ {
		fmt.Fprintf(&h, "\t\t&Msg%03d{Id: %d, TsMs: 1700000000%03d, UserId: %d, Code: %d, SessionId: \"sess-9f8e7d6c-%03d\", Page: \"/products/item-%03d/details\", Referrer: \"https://example.com/search?q=proto\", IsBot: %v, Value: 42.5, Attrs: map[string]string{\"env\": \"prod\", \"region\": \"eu-central-1\", \"tier\": \"gold\"}, Tags: []string{\"web\", \"v2\", \"mobile\"}, Extra: \"payload-extra-%03d\"},\n",
			i, 10000+i, i, 900000+i, 200+i%5, i, i, i%2 == 0, i)
	}
	h.WriteString("\t}\n}\n\n")
	if easyTag {
		h.WriteString("func AllNewFactories() []func() EasyMessage {\n\treturn []func() EasyMessage{\n")
		for i := 0; i < numMessages; i++ {
			fmt.Fprintf(&h, "\t\tfunc() EasyMessage { return &Msg%03d{} },\n", i)
		}
	} else {
		h.WriteString("func AllNewFactories() []func() any {\n\treturn []func() any{\n")
		for i := 0; i < numMessages; i++ {
			fmt.Fprintf(&h, "\t\tfunc() any { return &Msg%03d{} },\n", i)
		}
	}
	h.WriteString("\t}\n}\n")
	hPath := filepath.Join(outDir, "harness.go")
	if err := os.WriteFile(hPath, h.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", hPath, h.Len())
	return typesPath
}

func main() {
	pbDir := filepath.Join("gen", "pb")
	if err := os.MkdirAll(pbDir, 0o755); err != nil {
		panic(err)
	}
	fd := buildFileDesc()
	runPlugin(findTool("protoc-gen-go"), "paths=source_relative", fd, pbDir)
	runPlugin(findTool("protoc-gen-go-vtproto"), "paths=source_relative,features=marshal+unmarshal+size", fd, pbDir)
	generatePBHarness(pbDir)

	generateJSONModels(filepath.Join("gen", "model"), "model", false)
	easyTypes := generateJSONModels(filepath.Join("gen", "easymodel"), "easymodel", true)

	easyBin := findTool("easyjson")
	cmd := exec.Command(easyBin, easyTypes)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic(fmt.Errorf("easyjson failed: %w", err))
	}
}

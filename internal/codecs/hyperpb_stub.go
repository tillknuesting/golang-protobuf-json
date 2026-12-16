//go:build !amd64 && !arm64

package codecs

// ReferenceCodecs is empty on architectures unsupported by buf.build/go/hyperpb.
func ReferenceCodecs() []ReferenceCodec {
	return nil
}

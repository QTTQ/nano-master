package protobuf

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestProtobufSerialezer_Serialize(t *testing.T) {
	m := wrapperspb.String("hello")
	s := NewSerializer()

	b, err := s.Marshal(m)
	if err != nil {
		t.Error(err)
	}

	m1 := &wrapperspb.StringValue{}
	if err := s.Unmarshal(b, m1); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	// refer: https://developers.google.com/protocol-buffers/docs/reference/go/faq#deepequal
	if !proto.Equal(m, m1) {
		t.Fail()
	}
}

func BenchmarkSerializer_Serialize(b *testing.B) {
	m := wrapperspb.String("hello")
	s := NewSerializer()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := s.Marshal(m); err != nil {
			b.Fatalf("unmarshal failed: %v", err)
		}
	}
}

func BenchmarkSerializer_Deserialize(b *testing.B) {
	m := wrapperspb.String("hello")
	s := NewSerializer()

	d, err := s.Marshal(m)
	if err != nil {
		b.Error(err)
	}

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		m1 := &wrapperspb.StringValue{}
		if err := s.Unmarshal(d, m1); err != nil {
			b.Fatalf("unmarshal failed: %v", err)
		}
	}
}

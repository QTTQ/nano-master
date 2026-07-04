package protobuf

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// ErrWrongValueType 表示传入值不是 protobuf 消息。
var ErrWrongValueType = errors.New("protobuf: convert on wrong type value")

// Serializer 提供 protobuf 编解码实现。
type Serializer struct{}

// NewSerializer 创建 protobuf 编解码器。
func NewSerializer() *Serializer {
	return &Serializer{}
}

// Marshal 把 protobuf 消息编码成字节流。
func (s *Serializer) Marshal(v interface{}) ([]byte, error) {
	pb, ok := v.(proto.Message)
	if !ok {
		return nil, ErrWrongValueType
	}
	return proto.Marshal(pb)
}

// Unmarshal 把字节流解码到 protobuf 消息。
func (s *Serializer) Unmarshal(data []byte, v interface{}) error {
	pb, ok := v.(proto.Message)
	if !ok {
		return ErrWrongValueType
	}
	return proto.Unmarshal(data, pb)
}

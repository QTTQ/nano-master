package json

import (
	"encoding/json"
)

// Serializer 提供 JSON 编解码实现。
type Serializer struct{}

// NewSerializer 创建 JSON 编解码器。
func NewSerializer() *Serializer {
	return &Serializer{}
}

// Marshal 把对象编码成 JSON。
func (s *Serializer) Marshal(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

// Unmarshal 把 JSON 数据解码到目标对象。
func (s *Serializer) Unmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}

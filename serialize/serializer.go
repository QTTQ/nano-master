package serialize

// Marshaler 定义对象编码能力。
type Marshaler interface {
	Marshal(interface{}) ([]byte, error)
}

// Unmarshaler 定义对象解码能力。
type Unmarshaler interface {
	Unmarshal([]byte, interface{}) error
}

// Serializer 组合编码和解码能力。
type Serializer interface {
	Marshaler
	Unmarshaler
}

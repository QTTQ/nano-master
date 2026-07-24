package godot

import (
	"encoding/json"
	"errors"
)

// MessageType 是 Godot 与权威世界之间的稳定消息类型。
type MessageType string

// Godot 协议消息类型用于统一路由客户端命令和服务端快照。
const (
	MessageLogin        MessageType = "login"
	MessageInput        MessageType = "input"
	MessageSkill        MessageType = "skill"
	MessageSnapshot     MessageType = "snapshot"
	MessagePickup       MessageType = "pickup"
	MessageParty        MessageType = "party"
	MessageInstance     MessageType = "instance"
	MessageReturn       MessageType = "return"
	MessageHeartbeat    MessageType = "heartbeat"
	MessageHeartbeatAck MessageType = "heartbeat_ack"
)

// Envelope 是 Godot 可直接 JSON 编解码的统一消息封装。
type Envelope struct {
	Type    MessageType     `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// Encode 把协议载荷编码为统一 JSON 消息。
func Encode(messageType MessageType, payload any) ([]byte, error) {
	if messageType == "" {
		return nil, errors.New("godot message type is required")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Envelope{Type: messageType, Payload: data})
}

// Decode 校验消息类型并解码协议载荷。
func Decode(data []byte, expected MessageType, target any) error {
	var envelope Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}
	if envelope.Type != expected {
		return errors.New("unexpected Godot message type")
	}
	if target == nil {
		return errors.New("godot decode target is required")
	}
	return json.Unmarshal(envelope.Payload, target)
}

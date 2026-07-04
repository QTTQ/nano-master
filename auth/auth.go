package auth

import (
	"context"
	"errors"
)

var (
	// ErrInvalidCredential 表示传入的凭证无效或不存在。
	ErrInvalidCredential = errors.New("invalid credential")
)

// Identity 表示鉴权成功后返回的玩家身份。
// 当前只保留玩家 ID，后续可以继续挂接租户、渠道和权限信息。
type Identity struct {
	PlayerID string `json:"playerId"`
}

// Authenticator 定义接入层依赖的最小鉴权能力。
// 运行时只关心“凭证能否换出玩家身份”，不关心底层是 JWT、SDK 还是数据库。
type Authenticator interface {
	Authenticate(ctx context.Context, credential string) (Identity, error)
}

// StaticAuthenticator 是一个用于测试和本地开发的静态鉴权器。
type StaticAuthenticator struct {
	identities map[string]Identity
}

// NewStaticAuthenticator 创建一个静态鉴权器。
func NewStaticAuthenticator(identities map[string]Identity) *StaticAuthenticator {
	cloned := make(map[string]Identity, len(identities))
	for credential, identity := range identities {
		cloned[credential] = identity
	}
	return &StaticAuthenticator{identities: cloned}
}

// Authenticate 根据静态凭证表返回玩家身份。
func (a *StaticAuthenticator) Authenticate(_ context.Context, credential string) (Identity, error) {
	if a == nil {
		return Identity{}, ErrInvalidCredential
	}
	identity, ok := a.identities[credential]
	if !ok || identity.PlayerID == "" {
		return Identity{}, ErrInvalidCredential
	}
	return identity, nil
}

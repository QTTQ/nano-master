package transport

import "context"

// Server 描述一个可启停的底层传输服务。
type Server interface {
	Start(context.Context) error
	Stop(context.Context) error
}

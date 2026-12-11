package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// 本文件是 WebSocket 库的隔离层。
//
// 传输层对外只暴露这里定义的 MessageType、StatusCode 与读写语义，
// 业务代码与测试都不需要 import 具体的 WebSocket 库：换库只改这一处。
//
// 当前实现基于 github.com/gorilla/websocket。它与此前使用的 coder/websocket
// 有三处必须补齐的语义差异，封装层负责抹平：
//
//  1. gorilla 的读写是阻塞的，不接受 context。封装层用 deadline 实现取消：
//     ctx 到期或被取消时把底层 deadline 推到过去，让阻塞的调用立刻返回。
//  2. gorilla 的 Conn.Close 只关底层连接，不发关闭帧。封装层先发关闭帧再关连接。
//  3. gorilla 用 Upgrader.CheckOrigin 做来源校验。封装层保留与旧实现一致的
//     OriginPatterns 语义（同源放行 + path.Match 模式匹配），避免升级后来源策略悄悄变松。

// MessageType 表示一条 WebSocket 数据消息的类型。
type MessageType int

const (
	// MessageText 是文本消息。
	MessageText MessageType = websocket.TextMessage
	// MessageBinary 是二进制消息。
	MessageBinary MessageType = websocket.BinaryMessage
)

// StatusCode 是 WebSocket 关闭码（RFC 6455 第 11.7 节）。
type StatusCode int

const (
	// StatusNormalClosure 表示正常关闭。
	StatusNormalClosure StatusCode = websocket.CloseNormalClosure
	// StatusGoingAway 表示端点正在离开（进程关闭、页面跳转）。
	StatusGoingAway StatusCode = websocket.CloseGoingAway
	// StatusProtocolError 表示协议错误。
	StatusProtocolError StatusCode = websocket.CloseProtocolError
	// StatusPolicyViolation 表示对端违反了策略。
	StatusPolicyViolation StatusCode = websocket.ClosePolicyViolation
	// StatusMessageTooBig 表示消息超过上限。
	StatusMessageTooBig StatusCode = websocket.CloseMessageTooBig
	// StatusInternalError 表示服务端内部错误。
	StatusInternalError StatusCode = websocket.CloseInternalServerErr
)

// closeHandshakeTimeout 是发送关闭帧时等待写完成的上限。
//
// 关闭路径不能无限等：慢客户端可能一直不收，进程退出时更不能被它拖住。
const closeHandshakeTimeout = time.Second

// ErrConnClosed 表示连接已经关闭，不能再读写。
var ErrConnClosed = errors.New("websocket connection is closed")

// wsConn 是对底层 WebSocket 连接的薄封装，提供带 context 的读写。
//
// 并发约定（沿用 gorilla 的要求）：同一时刻只允许一个读调用和一个写调用，
// 读写可以互相并行。写调用额外由 writeMu 串行化，让上层不必自己保证。
type wsConn struct {
	conn *websocket.Conn

	writeMu sync.Mutex
	// closeOnce 保证关闭只执行一次：重复关闭对底层连接是无意义的。
	closeOnce sync.Once
	closeErr  error
}

// newWSConn 包装一条已经完成握手的底层连接。
func newWSConn(conn *websocket.Conn) *wsConn {
	return &wsConn{conn: conn}
}

// Read 读取一条完整消息。
//
// ctx 被取消或到期时，阻塞中的读会立刻返回 ctx 的错误。
// 注意：读超时之后 gorilla 认为连接状态已损坏，后续读会一直失败，
// 这与"取消即放弃这条连接"的语义一致。
func (c *wsConn) Read(ctx context.Context) (MessageType, []byte, error) {
	if c == nil || c.conn == nil {
		return 0, nil, ErrConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}

	stop := c.cancelOnDone(ctx, func() {
		// 把读 deadline 推到过去，让阻塞的读立刻失败返回。
		_ = c.conn.SetReadDeadline(time.Unix(1, 0))
	})
	defer stop()

	// ctx 自身带超时时，直接用它作为读 deadline，省掉一个监视协程。
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetReadDeadline(deadline)
	} else {
		_ = c.conn.SetReadDeadline(time.Time{})
	}

	kind, data, err := c.conn.ReadMessage()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return 0, nil, ctxErr
		}
		return 0, nil, err
	}
	return MessageType(kind), data, nil
}

// Write 发送一条完整消息。
//
// ctx 被取消或到期时，阻塞中的写会立刻返回 ctx 的错误。
func (c *wsConn) Write(ctx context.Context, kind MessageType, data []byte) error {
	if c == nil || c.conn == nil {
		return ErrConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	stop := c.cancelOnDone(ctx, func() {
		c.abortWrite()
	})
	defer stop()

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(deadline)
	} else {
		_ = c.conn.SetWriteDeadline(time.Time{})
	}

	if err := c.conn.WriteMessage(int(kind), data); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		// ctx 的 deadline 已经作为写 deadline 传给底层：写失败且是超时，
		// 就要按"写超时"上报，否则调用方只能看到一次普通写错误。
		if _, hasDeadline := ctx.Deadline(); hasDeadline && isTimeoutError(err) {
			return fmt.Errorf("websocket write timed out: %w", context.DeadlineExceeded)
		}
		return err
	}
	return nil
}

// abortWrite 打断正在阻塞的写。
//
// gorilla 的 Conn.SetWriteDeadline 只记录字段，真正下发到底层连接是在每次写帧之前，
// 因此它打不断已经阻塞的写；必须直接对底层 net.Conn 设 deadline。
// 两处都设：底层负责打断当前这次写，gorilla 字段负责让后续帧也别再写出去。
func (c *wsConn) abortWrite() {
	past := time.Unix(1, 0)
	_ = c.conn.SetWriteDeadline(past)
	if netConn := c.conn.NetConn(); netConn != nil {
		_ = netConn.SetWriteDeadline(past)
	}
}

// isTimeoutError 判断错误是否为超时。
func isTimeoutError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// Close 先发关闭帧再关闭底层连接；重复调用是安全的空操作。
func (c *wsConn) Close(code StatusCode, reason string) error {
	if c == nil || c.conn == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
		// 关闭帧发不出去也要关连接：进程退出时不能被慢客户端拖住。
		payload := websocket.FormatCloseMessage(int(code), reason)
		writeErr := c.conn.WriteControl(websocket.CloseMessage, payload, time.Now().Add(closeHandshakeTimeout))
		closeErr := c.conn.Close()
		if writeErr != nil && !errors.Is(writeErr, net.ErrClosed) {
			c.closeErr = writeErr
			return
		}
		c.closeErr = closeErr
	})
	return c.closeErr
}

// CloseNow 不发关闭帧，直接关闭底层连接。
func (c *wsConn) CloseNow() error {
	if c == nil || c.conn == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.closeErr = c.conn.Close()
	})
	return c.closeErr
}

// SetReadLimit 限制单条入站消息的字节数；超限时连接会被关闭。
func (c *wsConn) SetReadLimit(limit int64) {
	if c == nil || c.conn == nil {
		return
	}
	c.conn.SetReadLimit(limit)
}

// RemoteAddr 返回对端地址。
func (c *wsConn) RemoteAddr() net.Addr {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.RemoteAddr()
}

// cancelOnDone 在 ctx 结束时执行 onCancel，返回的函数用于停止监视。
//
// 用"取消时推 deadline"而不是"取消时关连接"：关闭连接是会话层的决定，
// 读写取消不应该越权把整条连接关掉。
func (c *wsConn) cancelOnDone(ctx context.Context, onCancel func()) func() {
	done := ctx.Done()
	if done == nil {
		return func() {}
	}
	stop := make(chan struct{})
	go func() {
		select {
		case <-done:
			onCancel()
		case <-stop:
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(stop) }) }
}

// wsUpgrader 封装 gorilla 的 Upgrader，来源校验沿用 OriginPatterns 语义。
type wsUpgrader struct {
	upgrader websocket.Upgrader
}

// newWSUpgrader 创建升级器。
//
// originPatterns 为空时只放行同源请求；非空时额外按 path.Match 匹配来源主机，
// 模式里带 "://" 时匹配 "scheme://host"。请求自身的主机永远放行。
func newWSUpgrader(originPatterns []string) *wsUpgrader {
	patterns := append([]string(nil), originPatterns...)
	return &wsUpgrader{upgrader: websocket.Upgrader{
		HandshakeTimeout: 0,
		CheckOrigin: func(request *http.Request) bool {
			return originAllowed(request, patterns)
		},
	}}
}

// Upgrade 把 HTTP 请求升级为 WebSocket 连接。
func (u *wsUpgrader) Upgrade(writer http.ResponseWriter, request *http.Request) (*wsConn, error) {
	conn, err := u.upgrader.Upgrade(writer, request, nil)
	if err != nil {
		return nil, err
	}
	return newWSConn(conn), nil
}

// originAllowed 判断请求来源是否被允许。
//
// 语义与升级前的实现保持一致，避免换库后来源策略悄悄变松：
//   - 没有 Origin 头（原生客户端、测试工具）一律放行；
//   - Origin 主机与请求主机相同（大小写不敏感）一律放行；
//   - 其余情况按 OriginPatterns 用 path.Match 匹配，模式含 "://" 时匹配 "scheme://host"。
func originAllowed(request *http.Request, originPatterns []string) bool {
	origin := request.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if strings.EqualFold(request.Host, parsed.Host) {
		return true
	}
	for _, pattern := range originPatterns {
		target := parsed.Host
		if strings.Contains(pattern, "://") {
			target = parsed.Scheme + "://" + parsed.Host
		}
		matched, err := path.Match(strings.ToLower(pattern), strings.ToLower(target))
		if err != nil {
			// 模式本身写错时按不匹配处理，不能因为一条坏模式把全部来源放过去。
			return false
		}
		if matched {
			return true
		}
	}
	return false
}

// ClientConn 是客户端 WebSocket 连接，供测试与工具使用。
//
// 服务端业务只用 ManagedWebSocketConn；这个类型存在的意义是让测试、压测工具
// 也不必直接 import 具体的 WebSocket 库。
type ClientConn struct {
	conn *wsConn
}

// Dial 建立一条客户端连接。
//
// header 可用于携带 Origin、Cookie 等握手头；不需要时传 nil。
func Dial(ctx context.Context, rawURL string, header http.Header) (*ClientConn, *http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dialer := websocket.Dialer{}
	conn, response, err := dialer.DialContext(ctx, rawURL, header)
	if err != nil {
		return nil, response, err
	}
	return &ClientConn{conn: newWSConn(conn)}, response, nil
}

// Read 读取一条完整消息；ctx 被取消或到期时立刻返回。
func (c *ClientConn) Read(ctx context.Context) (MessageType, []byte, error) {
	if c == nil || c.conn == nil {
		return 0, nil, ErrConnClosed
	}
	return c.conn.Read(ctx)
}

// Write 发送一条完整消息；ctx 被取消或到期时立刻返回。
func (c *ClientConn) Write(ctx context.Context, kind MessageType, data []byte) error {
	if c == nil || c.conn == nil {
		return ErrConnClosed
	}
	return c.conn.Write(ctx, kind, data)
}

// Close 先发关闭帧再关闭连接；重复调用是安全的空操作。
func (c *ClientConn) Close(code StatusCode, reason string) error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close(code, reason)
}

// CloseNow 不发关闭帧，直接关闭连接。
func (c *ClientConn) CloseNow() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.CloseNow()
}

// closeCodeOf 从读错误里取出对端给出的关闭码；不是关闭错误时返回 0。
func closeCodeOf(err error) int {
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) {
		return closeErr.Code
	}
	return 0
}

// Package idgen 提供持久化仓储使用的全局唯一 ID 生成器。
//
// 职责：给需要落盘的业务对象（补偿任务、快照、订单等）生成不会碰撞的 ID。
//
// 为什么不用 time.Now().UnixNano()：
// 时钟粒度取决于平台。Windows 上连续调用 time.Now() 可能返回完全相同的纳秒值，
// 一旦同一时刻批量创建对象，后创建的对象会按主键覆盖先创建的对象，
// 而且这种覆盖是静默的——补偿任务被覆盖意味着玩家资产丢失且无人察觉。
//
// 因此本包在时间戳之外再叠加两层：
//   - 进程内原子序号：保证同一进程内任意两次调用都不同，与时钟粒度无关；
//   - 进程级随机熵：保证跨进程、跨节点、跨重启的生成结果不会撞在一起。
package idgen

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var (
	// seq 是进程内单调递增序号，用来兜住同一时间戳内的多次调用。
	seq atomic.Uint64
	// entropy 是进程启动时取的一次随机熵，用来区分不同进程与不同节点。
	entropy string
)

func init() {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		// 随机源不可用时退化为启动时刻，仍然比纯时间戳安全。
		entropy = strconv.FormatInt(time.Now().UnixNano(), 36)
		return
	}
	entropy = hex.EncodeToString(buf)
}

// New 生成一个带前缀的全局唯一 ID。
//
// 组成依次为：前缀、毫秒时间戳、进程内序号、进程随机熵，全部用 base36 压缩长度。
// 同一进程内绝对不重复；跨进程重复需要同时命中相同毫秒与相同随机熵（2^48），可忽略。
func New(prefix string) string {
	var b strings.Builder
	if prefix != "" {
		b.WriteString(prefix)
		b.WriteByte('-')
	}
	b.WriteString(strconv.FormatInt(time.Now().UnixMilli(), 36))
	b.WriteByte('-')
	b.WriteString(strconv.FormatUint(seq.Add(1), 36))
	b.WriteByte('-')
	b.WriteString(entropy)
	return b.String()
}

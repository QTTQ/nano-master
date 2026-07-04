package app

// Config 描述应用级配置。
//
// 当前框架已经收敛为纯 MMO 运行时，因此不再暴露旧网络栈和集群栈的配置项。
// 后续如果需要挂接新网关、认证、存储模块，再从这里按需扩展。
type Config struct{}

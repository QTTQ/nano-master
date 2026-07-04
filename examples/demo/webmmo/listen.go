package main

import (
	"fmt"
	"net"
	"strings"
)

var defaultDemoListenCandidates = []string{
	"127.0.0.1:8080",
	"127.0.0.1:18080",
	"127.0.0.1:0",
}

// listenForDemoAddr 为演示服务打开监听端口。
// 显式配置地址时保持严格失败；未配置时按候选地址依次尝试，避免本地已有服务占用默认端口后直接无法启动。
func listenForDemoAddr(addr string) (net.Listener, string, error) {
	addr = strings.TrimSpace(addr)
	if addr != "" {
		listener, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, "", err
		}
		return listener, listener.Addr().String(), nil
	}
	return listenForDemoCandidates(defaultDemoListenCandidates)
}

// listenForDemoCandidates 依次尝试多个监听地址，返回首个成功结果。
func listenForDemoCandidates(candidates []string) (net.Listener, string, error) {
	var errs []string
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		listener, err := net.Listen("tcp", candidate)
		if err == nil {
			return listener, listener.Addr().String(), nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", candidate, err))
	}
	return nil, "", fmt.Errorf("listen demo server failed: %s", strings.Join(errs, "; "))
}

func demoURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s:%s", host, port)
}

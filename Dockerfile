# Nano 游戏服务器 - 多阶段构建
# 使用方式：
#   docker build -t nano-game-server .
#   docker run -p 8080:8080 nano-game-server ./examples/demo/godot/server

# 构建阶段
FROM golang:1.25-alpine AS builder

RUN apk add --no-cache gcc musl-dev

WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -o /build/server ./examples/demo/godot/server

# 运行阶段
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /build/server .
COPY --from=builder /build/examples/demo/godot/server/content.json ./content.json

EXPOSE 8080

ENTRYPOINT ["./server"]
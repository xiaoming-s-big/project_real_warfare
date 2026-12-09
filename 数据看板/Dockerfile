# ============================================================
# 后端服务 Dockerfile (已复用 XT 项目模式)
# 多阶段构建：编译 -> 最小运行镜像
# ============================================================

# ---------- 构建阶段 ----------
FROM golang:1.23-alpine AS builder

WORKDIR /app

# 设置 Go 代理以加快下载速度
ENV GOPROXY=https://goproxy.cn,direct

# 先复制依赖文件，利用缓存
COPY go.mod go.sum ./
RUN go mod download

# 复制源码并编译
COPY . .
# 静态编译，便于在 alpine 中运行
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o shortdrama .

# ---------- 运行阶段 ----------
FROM alpine:3.20

WORKDIR /app

# 安装基础依赖与时区数据
RUN apk add --no-cache tzdata ca-certificates
ENV TZ=Asia/Shanghai

# 复制二进制文件
COPY --from=builder /app/shortdrama .
# 复制静态资源文件，确保后端能作为备用服务正常提供页面
COPY --from=builder /app/public ./public

# 创建数据目录并确保 CSV 文件存在
# 映射宿主机的 ./data 到容器的 /app/data
RUN mkdir -p /app/data

EXPOSE 8080

CMD ["./shortdrama"]

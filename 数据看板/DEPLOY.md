# Short-V 数据分析看板部署指南

本项目采用 Docker Compose 进行一键式部署，集成了 Go 后端、Nginx 前端、MySQL 数据库及 Redis 缓存。

## 1. 环境准备

- 已安装 Docker 和 Docker Compose
- 确保端口 `80`, `3306`, `6379` 未被占用

## 2. 目录结构

确保项目目录如下：

```text
数据看板/
├── data/drama-stats.csv      # 原始数据文件
├── public/                   # HTML/CSS/JS 静态文件
├── internal/                 # 后端业务逻辑与分层代码
├── Dockerfile                # 后端构建文件
├── docker-compose.yml        # 容器编排文件
├── nginx.conf                # Nginx 配置文件
└── main.go                   # Go 后端入口
```

## 3. 部署步骤

### 第一步：创建环境变量文件

在根目录创建 `.env` 文件（可选，若不创建则使用默认配置）：

```env
MYSQL_ROOT_PASSWORD=your_secure_password
MYSQL_DATABASE=short_drama
```

### 第二步：启动服务

在根目录下执行：

```bash
docker-compose up -d --build
```

## 4. 常用管理命令

| 操作          | 命令                               |
| :---------- | :------------------------------- |
| **启动所有服务**  | `docker-compose up -d`           |
| **停止所有服务**  | `docker-compose down`            |
| **查看服务状态**  | `docker-compose ps`              |
| **查看后端日志**  | `docker-compose logs -f backend` |
| **重启某个服务**  | `docker-compose restart nginx`   |
| **重新构建并部署** | `docker-compose up -d --build`   |

## 5. 访问方式

- **前端界面**: <http://localhost:8081> (默认端口)
- **后端 API**: <http://localhost:8081/api/summary>

## 6. 注意事项

- **数据同步**: 系统启动时会自动解析 `data/drama-stats.csv` 并同步至 MySQL。如果更新了 CSV 文件，请重启后端服务：`docker-compose restart backend`。
- **持久化**: MySQL 数据存储在 Docker 卷中，即使容器销毁数据也不会丢失。

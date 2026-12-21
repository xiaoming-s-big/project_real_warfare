# AWS 生产运行与更新流程

## 当前部署状态

| 项目 | 当前值 |
| --- | --- |
| 服务器 | AWS EC2 `32.236.95.238` |
| 系统 | Amazon Linux 2023 |
| 项目目录 | `/opt/dashboard` |
| 看板端口 | `8082` |
| 访问地址 | `http://32.236.95.238:8082`（安全组放行后） |
| 原有 80/443 | 未停止、未修改 |
| MySQL/Redis | 仅容器网络，不发布宿主机端口 |

服务器本机已验证：

```bash
curl -I http://127.0.0.1:8082/
```

返回 `HTTP/1.1 200 OK` 即表示应用已运行。当前外网端口还需要在 AWS Security Group 中增加：

```text
TCP 8082 → 使用人员公网 IP /32
```

不要开放 `0.0.0.0/0`、`::/0`、3306、3308、6379、6381、8080、8081。

## 安全机制与限制

已落实：

- MySQL、Redis 没有宿主机端口映射。
- 后端只在 Docker 网络内使用 8080。
- 后端执行登录、角色和平台授权校验。
- 登录会话只保存令牌哈希；停用账号、改密、改授权会撤销旧会话。
- 外部数据接口仅管理员可访问。
- 导出接口重新执行日期、平台、单剧和账号权限过滤。
- 生产 `.env` 不放入发布包。

当前限制：

- 目前使用 HTTP `8082`，未启用 TLS；密码、会话和业务数据没有传输加密。
- 原有 80/443 已被其他服务占用，本项目没有覆盖它们。
- 当前聊天上下文曾出现 SSH 私钥、管理员密码和供应商 Token，正式运行后必须轮换。

## 下次发布：本地打包

在 Windows PowerShell 执行：

```powershell
Set-Location 'D:\walloutside\数据看板'
go test ./...
go vet ./...

tar -a -c -f 'D:\dashboard-release.zip' `
  Dockerfile `
  docker-compose.yml `
  docker-compose.prod.yml `
  nginx.conf `
  go.mod `
  go.sum `
  main.go `
  internal `
  public `
  README.md `
  EXTERNAL_DATA.md
```

不要打包：

```text
.env、SSH 私钥、*.sql、数据库卷、redis_data、*.log、.git
```

## 上传新版本

```powershell
scp -i 'D:\walloutside\jinghong.pem' `
  'D:\dashboard-release.zip' `
  ec2-user@32.236.95.238:/tmp/dashboard-release.zip
```

## 服务器更新

先登录并备份数据库：

```bash
ssh -i <SSH私钥> ec2-user@32.236.95.238
cd /opt/dashboard
umask 077
docker exec db-mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqldump -uroot --single-transaction --no-tablespaces --default-character-set=utf8mb4 "$MYSQL_DATABASE"' \
  > "/tmp/dashboard-backup-$(date +%Y%m%d-%H%M%S).sql"
```

保存上一版本后解压：

```bash
mkdir -p /opt/dashboard-releases/$(date +%Y%m%d-%H%M%S)
unzip -oq /tmp/dashboard-release.zip -d /opt/dashboard
rm -f /tmp/dashboard-release.zip
cd /opt/dashboard
```

不要覆盖服务器上的 `.env`。

校验并发布：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml config --quiet

docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml up -d --build
```

检查服务：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml ps

docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml logs --tail 100 backend nginx

curl -I http://127.0.0.1:8082/
```

只修改后端时可以执行：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml build backend

docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml up -d --no-deps backend
```

修改 Nginx 后：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml exec -T nginx nginx -t
docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml exec -T nginx nginx -s reload
```

## 回滚

恢复上一版本源码后重新执行：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml -f docker-compose.prod.yml up -d --build
```

普通发布禁止执行：

```bash
docker-compose down -v
```

该命令可能删除数据库和 Redis 命名卷。代码回滚通常不需要恢复数据库；只有确认数据库结构造成问题时才使用备份恢复。

## 发布验收

- AWS 安全组仅向授权 IP 放行 8082。
- `http://32.236.95.238:8082` 可以打开登录页。
- 登录、退出、修改密码正常。
- 普通用户只能看到授权平台。
- 内部数据日期、平台、趋势和排行榜正常。
- 外部数据批次、TOP10、评论明细正常。
- CSV/Excel 导出遵守日期、平台、字段和单剧筛选。
- 黄芽和 2048 同步日志正常，`sync_records` 无异常失败。
- MySQL/Redis 不可从公网连接。
- 每日数据库备份成功，并定期演练恢复。
# AWS 上线流程：公网 IP + HTTP 80 端口

适用于当前 Go + Nginx + MySQL + Redis 的 Docker Compose 项目。不要求购买域名，不要求 VPN。

访问地址：`http://EC2公网IP`，无需在地址后填写端口。

> 安全限制：HTTP 不加密登录密码、会话和业务数据。本方案要求把 80 端口来源限制为指定使用人员的公网 IP，不对所有人开放。IP 白名单仅限制访问来源，不能替代 HTTPS，也不能消除 HTTP 的传输风险。以后启用 HTTPS 后再将 COOKIE_SECURE 改为 true。本文是部署要求，不代表 AWS 环境已经完成配置或安全验收。

## 1. 创建 AWS 服务器

- EC2：Ubuntu 24.04 LTS，x86_64，建议至少 2 核 / 4GB 内存。
- 磁盘：40～60GB gp3 起步，按数据库增长调整。
- 绑定 Elastic IP 以固定公网地址。公网 IPv4、服务器、磁盘等均可能收费，配置 AWS 预算告警。
- 保存 SSH 私钥，开启 AWS 账号 MFA。

安全组入站规则：

| 端口 | 来源 | 用途 |
| --- | --- | --- |
| TCP 22 | 仅管理员公网 IP /32 | SSH 管理 |
| TCP 80 | 仅指定使用人员公网 IP /32，每个 IP 单独一条规则 | 网页及 API |

不要开放 3306、3308、6379、6381、8080、8081。允许服务器出站访问供应商 API、镜像仓库和软件源。不要为了调试数据库把数据库端口开放给所有人。

- 不添加 `0.0.0.0/0` 或 `::/0` 的网页、SSH、数据库入站规则。
- 没有 IPv6 使用需求时不配置 IPv6 入站；如启用 IPv6，也必须按实际授权地址限制，避免绕过 IPv4 白名单。
- 使用人员公网 IP 变化后需更新白名单；同一公网出口的其他设备也可能连接，因此登录鉴权仍必须保留。
- AWS 安全组与容器端口隔离同时落实，不仅依赖服务器防火墙。Docker 发布端口可能与主机防火墙规则存在交互，MySQL、Redis 应直接取消宿主机端口映射。

下面 Linux 命令均在 EC2 SSH 终端执行，Windows 命令单独标注。

## 2. 安装 Docker

使用 Ubuntu 仓库中的 Docker 和 Compose v2：

```bash
sudo apt-get update
sudo apt-get install -y docker.io docker-compose-v2 openssl
sudo systemctl enable --now docker
sudo docker version
sudo docker compose version
sudo mkdir -p /opt/dashboard
sudo chown "$USER":"$USER" /opt/dashboard
```

如所选镜像的软件源不提供 docker-compose-v2，按 Docker 官方 Ubuntu 安装文档安装 Compose 插件，不混用旧版 docker-compose v1。

## 3. 上传项目

上传源码至 `/opt/dashboard`，至少包括：

```text
Dockerfile
docker-compose.yml
.dockerignore
nginx.conf
go.mod
go.sum
main.go
internal/
public/
```

可使用 SFTP 客户端，通过 SSH 私钥连接 EC2 上传。不要上传本机 `.env`、数据库卷目录、临时文件或供应商令牌文本。

本机源码根目录：`D:\walloutside\数据看板`。

## 4. 创建生产配置（80 端口）

```bash
cd /opt/dashboard
umask 077
cp docker-compose.yml compose.aws.yml
nano compose.aws.yml
```

在复制出的 `compose.aws.yml` 中修改以下内容；本地开发用的原文件不需要修改。

### 4.1 取消数据库和 Redis 的宿主机端口映射

删除 mysql 服务中的整个 ports 块：

```yaml
ports:
  - "${MYSQL_PORT:-3308}:3306"
```

删除 redis 服务中的整个 ports 块：

```yaml
ports:
  - "${REDIS_PORT:-6381}:6379"
```

容器间仍通过 mysql:3306、redis:6379 通信，不依赖宿主机映射。

### 4.2 修正健康检查

mysql 的 healthcheck.test 替换为：

```yaml
test: ["CMD-SHELL", "MYSQL_PWD=\"$$MYSQL_ROOT_PASSWORD\" mysql -h 127.0.0.1 -uroot -e 'SELECT 1' >/dev/null 2>&1"]
```

redis 服务增加环境变量，并替换 healthcheck.test：

```yaml
environment:
  REDIS_PASSWORD: ${REDIS_PASSWORD}
healthcheck:
  test: ["CMD-SHELL", "REDISCLI_AUTH=\"$$REDIS_PASSWORD\" redis-cli ping | grep -qx PONG"]
  interval: 5s
  timeout: 3s
  retries: 5
```

原来的 MySQL 健康检查写死了开发密码，Redis 检查未鉴权，不要直接照搬到生产。

### 4.3 创建服务器专用 .env

下列命令生成随机初始密码，不会输出密码到终端：

```bash
cd /opt/dashboard
umask 077
cat > .env <<EOF
NGINX_PORT=80
MYSQL_DATABASE=short_drama
MYSQL_ROOT_PASSWORD=$(openssl rand -hex 24)
REDIS_PASSWORD=$(openssl rand -hex 24)
ADMIN_INITIAL_PASSWORD=$(openssl rand -hex 16)
COOKIE_SECURE=false
PARTNER2048_API_URL=https://mdaiapi.2346dv1m.work/api/v1/partner/short-drama/daily-report
PARTNER2048_REPORT_TOKEN=
HUANGYA_SYNC_START_DATE=2026-12-12
PARTNER2048_SYNC_START_DATE=2026-12-12
EOF
chmod 600 .env compose.aws.yml
nano .env
```

在编辑器中填写实际的 `PARTNER2048_REPORT_TOKEN`，按业务需要修改两个同步起点。不要再次执行上述生成命令覆盖已经使用的配置。

当前 nginx 的端口声明为 `${NGINX_PORT:-8081}:80`，设置 `NGINX_PORT=80` 后即为宿主机 80 → 容器 80，无需修改后端端口。

当前 Nginx 配置是单个 server，可接受公网 IP 请求，无需购买域名。HTTP 下必须保持 `COOKIE_SECURE=false`，否则浏览器不会正常使用 Secure 会话 Cookie；这不代表 HTTP 是安全的。

```bash
sudo docker compose -f compose.aws.yml config --quiet
```

不要执行不带 --quiet 的 config 后把输出发给别人，解析后的配置会包含密码。

建议在每个服务增加日志轮转配置，防止日志占满磁盘：

```yaml
logging:
  driver: json-file
  options:
    max-size: "10m"
    max-file: "3"
```

## 5. 迁移当前数据库

需要保留现有数据时执行本节；空库上线可跳过导入，直接进入下一节。

### 5.1 本机导出（Windows PowerShell）

导出过程中尽量暂停改账号及其他业务写入；使用一致性快照，不停止 MySQL：

```powershell
Set-Location 'D:\walloutside\数据看板'
docker compose exec -T mysql sh -c 'MYSQL_PWD=$MYSQL_ROOT_PASSWORD mysqldump -uroot --single-transaction --no-tablespaces --default-character-set=utf8mb4 "$MYSQL_DATABASE" > /tmp/dashboard-migration.sql'
if ($LASTEXITCODE -ne 0) { throw '数据库导出失败' }
docker compose cp mysql:/tmp/dashboard-migration.sql "$env:TEMP\dashboard-migration.sql"
docker compose exec -T mysql rm -f /tmp/dashboard-migration.sql
```

使用容器内文件加 docker cp，避免旧版 PowerShell 的文本重定向改变 SQL 的中文编码。

通过 SFTP 把导出文件传到 EC2 的 `/opt/dashboard/migration.sql`，不要放进 public 目录。SQL 含业务数据及账户哈希，应限制权限，不提交到 Git。

### 5.2 EC2 导入

先只启动数据库和 Redis，避免导入前后端自动拉数：

```bash
cd /opt/dashboard
chmod 600 migration.sql
sudo docker compose -f compose.aws.yml up -d mysql redis
sudo docker compose -f compose.aws.yml ps
```

等待 MySQL 为 healthy 后执行：

```bash
sudo docker compose -f compose.aws.yml exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql --default-character-set=utf8mb4 -uroot "$MYSQL_DATABASE"' < migration.sql
```

导入成功再启动后端。不要把本机 MySQL 的命名卷目录直接复制给不同环境的 MySQL。

完整迁移 users 会保留现有账号及密码；ADMIN_INITIAL_PASSWORD 只创建不存在的初始 admin，不会重置已迁移账号。旧会话也可能被复制，建议在导入成功后、对外访问前执行以下命令清空旧会话，要求所有用户重新登录：

```bash
sudo docker compose -f compose.aws.yml exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot "$MYSQL_DATABASE" -e "DELETE FROM login_sessions;"'
```

## 6. 构建与启动

```bash
cd /opt/dashboard
sudo docker compose -f compose.aws.yml up -d --build
sudo docker compose -f compose.aws.yml ps
sudo docker compose -f compose.aws.yml logs --tail 80 backend
curl -I http://127.0.0.1/
```

浏览器访问：

```text
http://你的EC2公网IP
```

不要写成 https://，当前流程没有配置 TLS。新建空库的初始账号是 admin，在服务器 .env 中查看生成的初始密码，首次登录需修改。迁移旧库则使用原账号。

## 7. 上线验收

- 登录、修改密码、退出正常。
- 普通账号只能看到被授权平台。
- 全部平台包含已授权的 2048，图表与明细筛选联动正常。
- 黄芽和 2048 接口能从 AWS 服务器连通。
- 数据统一进入 drama_stats，没有 2048 专用表。
- sync_records 按 source 区分 huangya 与 2048。
- 黄芽每日北京时间 02:00；2048 每日北京时间 03:00。
- 2048 遇到 503 等待 10 秒重试，最多重试 3 次；每日刷新最近 8 天。
- 启动与小时补漏也会调用接口，不仅限于凌晨任务。
- 使用浏览器开发者工具确认 ECharts、Tailwind、图标 CDN 能正常加载。当前页面仍依赖外部 CDN。
- 从外部确认只有预期的 80 和受限 22 可访问，数据库及缓存不对公网提供端口。
- 分别从白名单与非白名单网络验证：前者可打开登录页，后者无法连接 80；22 只允许管理员来源。检查实例关联的所有安全组，避免其他安全组存在宽松规则。
- 检查 IPv4 和 IPv6 入站规则；数据库端口从公网不可连接。安全组白名单不代表 HTTP 已加密，仍需明确接受该限制。

数据库核对（通过容器执行，不公开数据库端口）：

```bash
sudo docker compose -f compose.aws.yml exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot "$MYSQL_DATABASE" -e "SELECT platform,stat_date,COUNT(*) AS row_count FROM drama_stats GROUP BY platform,stat_date ORDER BY stat_date DESC,platform; SELECT source,stat_date,status,row_count,last_error FROM sync_records ORDER BY source,stat_date;"'
```

## 8. 后续发布与回滚

每次发布前备份数据库，同时保存上一版源码、public 静态资源、配置和镜像。前端是宿主机目录挂载，仅回滚后端镜像不能回滚页面。

```bash
cd /opt/dashboard
sudo docker compose -f compose.aws.yml build backend
sudo docker compose -f compose.aws.yml up -d --no-deps backend
```

更新 Nginx 配置后验证并重新加载：

```bash
sudo docker compose -f compose.aws.yml exec -T nginx nginx -t
sudo docker compose -f compose.aws.yml exec -T nginx nginx -s reload
```

如果重新创建 backend 后出现 502，检查并重新加载 Nginx，使其重新解析后端容器地址。日常修改环境变量使用 up -d 重新创建相关服务，不只执行 restart。

出现问题时恢复上一版源码/静态资源并重新构建；数据库结构变更需要另行评估，不能保证旧代码兼容新结构。仅在明确需要且确认数据损失范围时才恢复数据库备份。

**普通发布禁止执行 `docker compose down -v`，它会删除命名卷。** 不要通过清空数据库解决启动错误，也不要仅修改 .env 就认为已修改现有 MySQL 用户密码。

## 9. 备份与运维

- 每天对 MySQL 执行一致性逻辑备份，并同步到私有、加密的 S3 存储。
- EC2 使用最小权限 IAM Role 访问备份桶，不在服务器源码中保存 AWS 长期密钥。
- 备份设置保留周期，并实际演练恢复；EBS 快照不能完全代替数据库备份策略。
- SQL 导入文件确认安全备份后从服务器及本机临时目录移除，不长期遗留敏感副本。
- 配置磁盘、CPU、内存、容器和费用告警；检查供应商令牌有效期及同步失败日志。
- 服务器需要出站网络访问软件源、镜像仓库、页面 CDN 和供应商接口。

本文只提供部署流程，没有在你的 AWS 账号中创建资源，也没有修改本地 8081 开发入口。
# AWS 上线流程：公网 IP + HTTP 80 端口

## 0. 需求说明的正确理解

原始需求中出现了类似以下表述：

```text
www.yoxi888.cc
32.236.95.238
ec2-user
先试试能不能访问 www.youxi888.cc/djkb
新建一个 yoxi888.cc/kanban 的项目
部署在 djkb 里面，就能直接访问了
```

这段话应按下面的技术方案理解：

1. 服务器是 `32.236.95.238`，SSH 用户是 `ec2-user`。
2. 已确认的域名是 `www.yoxi888.cc`。`www.youxi888.cc` 是不同拼写的域名，不能默认视为同一个域名；上线前必须以 DNS 和证书实际配置为准。
3. 不让看板直接抢占服务器现有的 80/443。目标服务器原来已经有网站服务监听 80/443，因此看板使用自己的 Docker 服务和内部端口，再由现有 Nginx 做路径反向代理。
4. 正式看板入口为：

   ```text
   https://www.yoxi888.cc/kanban/
   ```

5. “部署在 djkb 里面”不是把看板覆盖进原网站、共用原网站数据库或删除原系统，而是指在同一台服务器和现有 HTTPS 域名下增加一个独立的路径入口。看板自己的 Docker 容器、MySQL 数据卷、Redis 数据卷、账号和同步记录保持独立。
6. 看板内部仍运行在 `127.0.0.1:8082`，外部用户通过 `/kanban/` 访问，不需要直接开放 8082。`/kanban/api/` 由现有 Nginx 转发到看板 API。
7. 历史 `/djkb/` 路径可以保留作为兼容入口，但新文档、测试和日常使用统一使用 `/kanban/`。更换路径只改变访问入口，不改变数据库数据。

正确的上线结构是：

```text
浏览器
  ↓ HTTPS
www.yoxi888.cc/kanban/
  ↓ 现有 Nginx 路径反向代理
看板 Nginx 容器：127.0.0.1:8082
  ↓ Docker 网络
Go Backend → MySQL / Redis
```

不要把 `www.youxi888.cc/djkb`、`www.yoxi888.cc/djkb` 和 `www.yoxi888.cc/kanban` 混写在新的部署命令中；先确认最终域名和路径，再修改 Nginx。

适用于当前 Go + Nginx + MySQL + Redis 的 Docker Compose 项目。不要求购买域名，不要求 VPN。

正式访问地址：`https://www.yoxi888.cc/kanban/`。直接访问 `http://EC2公网IP:8082` 仅用于服务器内部或临时诊断，不作为最终用户入口。

> 安全限制：HTTP 不加密登录密码、会话和业务数据。本方案要求把 80 端口来源限制为指定使用人员的公网 IP，不对所有人开放。IP 白名单仅限制访问来源，不能替代 HTTPS，也不能消除 HTTP 的传输风险。以后启用 HTTPS 后再将 COOKIE_SECURE 改为 true。本文是部署要求，不代表 AWS 环境已经完成配置或安全验收。

## 1. 创建 AWS 服务器

- EC2：Amazon Linux 2023，x86_64，建议至少 2 核 / 4GB 内存。本项目当前目标服务器已确认是 Amazon Linux 2023，不要执行 Ubuntu 的 apt 命令。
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

### 当前目标 EC2 的上线前阻塞检查

截图中的目标服务器 `32.236.95.238` 已确认是 Amazon Linux 2023，但此前只读检查发现该机已有其他服务监听 TCP 80、443，且本机回环地址已有 3306 等服务。**不要直接执行本项目的生产启动命令抢占 80。** 先在服务器上确认现有 Nginx 配置、systemd 服务、容器和网站归属：

```bash
sudo ss -lntp
sudo systemctl --type=service --state=running
sudo nginx -T 2>/dev/null | sudo tee /tmp/nginx-effective.conf >/dev/null || true
sudo docker ps -a 2>/dev/null || true
```

只有在确认现有 80/443 服务属于本项目、可以停用或已安排反向代理切换窗口后，才能让本项目绑定 80。若现有网站必须保留，应由现有 Nginx 按路径或上游转发到本项目，并另行设计 Cookie、静态资源和安全组；不要覆盖未知站点配置。之前检查还发现 Docker 尚未安装，且端口 19999 等监控服务可能存在，必须保留并检查其安全组规则。

````sql
www.yoxi888.cc
32.236.95.238
ec2-user
这是服务器
你先试试能不能访问
www.youxi888.cc/djkb
新建一个 yoxi888.cc/kanban 的项目


【www.yoxi888.cc/djkb
部署在djkb 这个里面
就能直接访问了
你接口给到这个域名
可以这样理解，但需要稍微准确一点：

> 对方的意思是：把看板系统部署到服务器现有域名下的 `/djkb` 路径，通过域名直接访问，而不是让用户访问服务器 IP 加端口。

也就是：

```text
https://www.yoxi888.cc/djkb/
```

而不是：

```text
http://32.236.95.238:8082
```

“部署在 djkb 里面”不是把系统文件塞进原网站目录，也不是覆盖原有系统，而是：

```text
www.yoxi888.cc/djkb/
        ↓
Nginx 反向代理
        ↓
看板 Docker 服务
        ↓
Go Backend / MySQL / Redis
```

“接口给到这个域名”也是指前端和后端 API 统一通过这个域名路径访问，例如：

```text
https://www.yoxi888.cc/djkb/api/auth/login
https://www.yoxi888.cc/djkb/api/dramas
https://www.yoxi888.cc/djkb/api/summary
```

所以你可以回复对方：

> 是的，你的理解基本正确：看板系统通过现有域名的 `/djkb/` 路径提供访问，前端和后端接口也统一走这个域名路径。它不是覆盖原网站，而是由 Nginx 将 `/djkb/` 请求转发到独立运行的看板 Docker 服务。当前我们后来把正式入口调整为 `/kanban/`，因此最终地址是 `https://www.yoxi888.cc/kanban/`；原 `/djkb/` 只是旧路径兼容入口。】
````



## 2. 安装 Docker

使用 Amazon Linux 2023 的 dnf 安装 Docker 和 Compose 插件：

```bash
sudo dnf update -y
sudo dnf install -y docker openssl
sudo systemctl enable --now docker
sudo usermod -aG docker "$USER"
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
docker-compose.prod.yml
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

生产直接使用仓库中的 `docker-compose.prod.yml` 覆盖本地开发配置。它取消 MySQL/Redis 宿主机端口映射，并要求生产秘密显式配置；不要复制成手工 compose 文件。

### 4.1 创建服务器专用 .env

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
JWT_SECRET=$(openssl rand -hex 32)
PARTNER2048_API_URL=https://mdaiapi.2346dv1m.work/api/v1/partner/short-drama/daily-report
PARTNER2048_REPORT_TOKEN=
HUANGYA_SYNC_START_DATE=2026-12-12
PARTNER2048_SYNC_START_DATE=2026-12-12
EOF
chmod 600 .env
nano .env
```

在编辑器中填写实际的 `PARTNER2048_REPORT_TOKEN`，按业务需要修改两个同步起点。不要再次执行上述生成命令覆盖已经使用的配置。

生产覆盖文件使用 `${NGINX_PORT}:80`，设置 `NGINX_PORT=80` 后即为宿主机 80 → 容器 80，无需修改后端端口。

当前 Nginx 配置是单个 server，可接受公网 IP 请求，无需购买域名。HTTP 下必须保持 `COOKIE_SECURE=false`，否则浏览器不会正常使用 Secure 会话 Cookie；这不代表 HTTP 是安全的。

```bash
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml config --quiet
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
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d mysql redis
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml ps
```

等待 MySQL 为 healthy 后执行：

```bash
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql --default-character-set=utf8mb4 -uroot "$MYSQL_DATABASE"' < migration.sql
```

导入成功再启动后端。不要把本机 MySQL 的命名卷目录直接复制给不同环境的 MySQL。

完整迁移 users 会保留现有账号及密码；ADMIN_INITIAL_PASSWORD 只创建不存在的初始 admin，不会重置已迁移账号。旧会话也可能被复制，建议在导入成功后、对外访问前执行以下命令清空旧会话，要求所有用户重新登录：

```bash
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot "$MYSQL_DATABASE" -e "DELETE FROM login_sessions;"'
```

## 6. 构建与启动

```bash
cd /opt/dashboard
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml ps
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml logs --tail 80 backend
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
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot "$MYSQL_DATABASE" -e "SELECT platform,stat_date,COUNT(*) AS row_count FROM drama_stats GROUP BY platform,stat_date ORDER BY stat_date DESC,platform; SELECT source,stat_date,status,row_count,last_error FROM sync_records ORDER BY source,stat_date;"'
```

## 8. 后续发布与回滚

每次发布前备份数据库，同时保存上一版源码、public 静态资源、配置和镜像。前端是宿主机目录挂载，仅回滚后端镜像不能回滚页面。

```bash
cd /opt/dashboard
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml build backend
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --no-deps backend
```

更新 Nginx 配置后验证并重新加载：

```bash
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml exec -T nginx nginx -t
sudo docker compose -f docker-compose.yml -f docker-compose.prod.yml exec -T nginx nginx -s reload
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

本文只提供部署流程；当前看板按独立 Docker 服务部署在 EC2，并通过现有 Nginx 的 `/kanban/` 路径提供 HTTPS 访问。它没有覆盖原有 80/443 网站，也没有修改本地 8081 开发入口。后续更新代码时只替换看板项目文件并重新创建看板容器，不删除数据库卷。
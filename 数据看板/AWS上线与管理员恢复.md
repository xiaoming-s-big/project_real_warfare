# AWS 上线、更新与管理员密码恢复

## 1. 当前生产访问地址

当前看板已经部署在 AWS EC2：

```text
https://www.yoxi888.cc/djkb/
```

当前服务器信息：

```text
公网 IP：32.236.95.238
SSH 用户：ec2-user
项目目录：/opt/dashboard
看板容器端口：8082
```

现有网站的 80/443 端口没有停止或覆盖。服务器现有 Nginx 已将：

```text
/djkb/     → 看板前端
/djkb/api/ → 看板后端 API
```

访问 `/djkb/api/auth/me` 在未登录时返回 401 是正常的，说明接口代理已生效。

## 2. AWS 安全规则

当前看板实际由现有 HTTPS 域名代理，不需要再对公网开放 8082。生产安全组建议：

| 端口 | 来源 | 用途 |
| --- | --- | --- |
| TCP 22 | 管理员公网 IP `/32` | SSH |
| TCP 80/443 | 按现有网站策略 | HTTPS 网站 |

不要开放：

```text
3306、3308、6379、6381、8080、8081、8082
```

MySQL、Redis、Go 后端只在 Docker 网络或服务器本机使用。

## 3. 登录测试

浏览器打开：

```text
https://www.yoxi888.cc/djkb/
```

如果刚重置过密码：

1. 使用账号 `admin`。
2. 手动输入临时密码，不要复制前后空格或换行。
3. 如果浏览器仍显示旧页面，按 `Ctrl + F5`。
4. 如果仍然异常，使用无痕窗口测试。
5. 登录后立即修改密码。

密码输入错误多次后可能触发登录限流。等待限流窗口结束后再测试，不要连续重复尝试。

## 4. SSH 登录服务器

Windows PowerShell：

```powershell
ssh -i 'D:\walloutside\jinghong.pem' ec2-user@32.236.95.238
```

当前 SSH 私钥曾经出现在聊天上下文中，正式上线后应更换密钥。不要把私钥提交 Git、上传服务器或发给其他人。

## 5. 忘记管理员密码：安全重置

数据库只保存 bcrypt 密码哈希，不能查看原密码。忘记密码时，在服务器 SSH 终端执行以下命令。

### 5.1 交互式输入临时密码

```bash
cd /opt/dashboard
read -r -s -p '请输入新的管理员临时密码: ' NEW_ADMIN_PASSWORD
printf '\n'
printf '%s\n' "$NEW_ADMIN_PASSWORD" | docker-compose \
  --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml \
  exec -T backend ./shortdrama reset-admin-password
unset NEW_ADMIN_PASSWORD
```

要求：

- 密码长度 6～72 字节。
- 使用随机、临时、未在其他系统使用过的密码。
- 密码通过标准输入传给程序，不作为命令行参数。
- 不要把密码写入 `.env`，也不要写入 Shell 历史。

命令成功时会显示：

```text
Admin password reset; all admin sessions revoked. Change password on next login.
```

### 5.2 登录

```text
地址：https://www.yoxi888.cc/djkb/
账号：admin
密码：刚才输入的临时密码
```

登录后立即从右上角账户菜单修改密码。修改密码会撤销旧会话。

### 5.3 如果页面仍提示登录失败

先确认服务状态：

```bash
cd /opt/dashboard
docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml ps
```

查看后端日志，但不要把包含敏感信息的完整日志发到公共群组：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml logs --tail 100 backend
```

确认域名代理：

```bash
curl -I https://www.yoxi888.cc/djkb/
curl -i https://www.yoxi888.cc/djkb/api/auth/me
```

未登录的 `/djkb/api/auth/me` 返回 `401 Unauthorized` 属于正常结果。

## 6. 日常发布流程

### 6.1 本地打包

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
.env
SSH 私钥
*.sql
数据库卷目录
redis_data/
*.log
.git/
```

### 6.2 上传

```powershell
scp -i 'D:\walloutside\jinghong.pem' `
  'D:\dashboard-release.zip' `
  ec2-user@32.236.95.238:/tmp/dashboard-release.zip
```

### 6.3 服务器更新

先 SSH 登录并备份数据库：

```bash
cd /opt/dashboard
umask 077
docker exec db-mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqldump -uroot --single-transaction --no-tablespaces --default-character-set=utf8mb4 "$MYSQL_DATABASE"' \
  > "/tmp/dashboard-backup-$(date +%Y%m%d-%H%M%S).sql"
```

保存旧版本后解压：

```bash
mkdir -p /opt/dashboard-releases/$(date +%Y%m%d-%H%M%S)
unzip -oq /tmp/dashboard-release.zip -d /opt/dashboard
rm -f /tmp/dashboard-release.zip
cd /opt/dashboard
```

不要覆盖服务器上的 `.env`。

校验并更新：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml config --quiet

docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml up -d --build
```

检查：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml ps

docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml logs --tail 100 backend nginx

curl -I http://127.0.0.1:8082/
curl -I https://www.yoxi888.cc/djkb/
```

## 7. 回滚

恢复上一版本源码后重新执行：

```bash
docker-compose --env-file .env \
  -f docker-compose.yml \
  -f docker-compose.prod.yml up -d --build
```

普通发布禁止执行：

```bash
docker-compose down -v
```

这可能删除数据库和 Redis 命名卷。代码回滚通常不需要恢复数据库；数据库恢复必须先确认备份和数据影响范围。

## 8. 安全注意事项

- 当前 HTTPS 由现有 `www.yoxi888.cc` Nginx/Certbot 配置提供。
- 看板通过 `/djkb/` 路径代理，不直接占用 443。
- MySQL、Redis 没有宿主机端口映射。
- 不要把 `/opt/dashboard/.env` 发给任何人。
- 当前聊天上下文曾出现 SSH 私钥、管理员密码和供应商 Token，正式上线后必须轮换。
- 每天备份数据库，并定期演练恢复。
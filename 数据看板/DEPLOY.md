# Short-V 数据分析看板部署指南

## 登录、权限与管理员恢复

- 首次部署在 `.env` 设置 `ADMIN_INITIAL_PASSWORD`（6-72字节），创建唯一初始 `admin`，首次登录必须修改密码。之后重启不会覆盖密码。对外部署启用 HTTPS 并设置 `COOKIE_SECURE=true`。
- `users` 保存账号、bcrypt 密码哈希、角色、启用状态、授权平台 JSON、会话版本和逻辑删除时间；`login_sessions` 仅保存会话令牌的 SHA-256 哈希及过期时间。账号删除不删除业务统计。
- 管理员可创建普通账号、编辑平台授权、停用、删除、重置密码。普通账号的所有明细、汇总、趋势查询均受后端平台授权限制；账户管理和手动同步仅管理员可用。停用、删除、重置、改密、更新授权后旧会话失效。空授权表示无数据权限。
- 忘记管理员密码时，在项目目录 PowerShell 中执行以下命令。不要把明文密码直接写进数据库，不要使用公共在线哈希网站。新密码从标准输入传入，不作为命令行参数：

```powershell
$secret = Read-Host '请输入新的管理员临时密码' -AsSecureString
$ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secret)
try {
    $plain = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr)
    $plain | docker compose exec -T backend ./shortdrama reset-admin-password
} finally {
    [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)
    $plain = $null
}
```

恢复命令更新 `users.password_hash`、启用管理员、要求下次改密并撤销全部管理员会话。`ADMIN_INITIAL_PASSWORD` 只用于首次创建，不是忘记密码时的重置开关。登录失败每账号及连接地址限流（10次/15分钟，单实例内存），生产环境建议在网关补充限流。目前不开放用户注册、新增管理员、外部数据访问管理或操作审计界面。

本项目采用 Docker Compose 进行一键式部署，集成了 Go 后端、Nginx 前端、MySQL 数据库及 Redis 缓存。

## 1. 环境准备

- 已安装 Docker 和 Docker Compose
- 确保端口 `80`, `3306`, `6379` 未被占用

## 2. 目录结构

确保项目目录如下：

```text
数据看板/
├── data/                     # 历史数据文件（不再自动导入）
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

- **数据同步**: 启动时及每天凌晨 02:00 自动补齐历史缺失/失败日期，并刷新最近 7 天（不早于同步起点）；每小时第 15 分钟重试缺失/失败日期。保留 `POST /api/huangya-sync?stat_date=YYYY-MM-DD` 指定日期同步，不再提供 CSV 导入、外部数据库同步和手动数据去重功能。
- **历史起点**: 可在 `.env` 中设置 `HUANGYA_SYNC_START_DATE=2026-12-01`，随后执行 `docker compose up -d backend` 更新环境。不配置时从本地最早业务数据或同步记录日期开始，空库从昨天开始。系统无法自动发现早于本地起点的历史数据，需配置该日期。对方历史保留范围需向数据源确认。
- **同步记录**: `sync_records` 按日记录成功/失败、返回数量和错误；业务入库与成功状态在同一事务提交。接口业务成功且返回空列表按成功处理，最近 7 天会定期重拉以应对延迟产出；若对方空列表不代表最终无数据，需按其协议调整。当前并发锁针对单后端实例，多副本部署需另加分布式锁。
- **持久化**: MySQL 数据存储在 Docker 卷中，即使容器销毁数据也不会丢失。

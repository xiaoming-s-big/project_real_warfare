# 数据看板：数据接入说明

本文说明当前已实现的数据接入方式。部署及账号恢复操作见 [DEPLOY.md](DEPLOY.md)。

## 1. 整体链路

```text
黄芽汇总接口 ── POST 按日拉取 ──┐
                              ├─ Go 后端校验、字段转换、事务写入
2048 日报接口 ─ GET 按日拉取 ───┘
                                      │
                                      ▼
                          MySQL：drama_stats
                          通过 platform 区分子平台
                                      │
                           清理 Redis 查询缓存
                                      │
                                      ▼
                       本系统 API → 前端看板展示
```

- 所有子平台业务明细统一写入 `drama_stats`，不创建平台专用业务表。
- 2048 与其他平台同级，平台编号为字符串 `2048`，属于“全部平台”的一部分。
- 前端不直接调用供应商接口，也不接触供应商令牌。
- 后端查询按账号的平台授权过滤；“全部平台”表示当前账号有权限的平台。
- 代码保留可选 Kafka 消费入口，默认关闭；目前主要接入方式为 HTTP 主动拉取，不是 CSV 导入。

## 2. 黄芽汇总接口

| 项目 | 当前实现 |
| --- | --- |
| 方法 | `POST` |
| 默认地址 | `http://jgdj-web-api.qrs1xynf.work/web/dataReport/findDramaStatAll` |
| Content-Type | `application/json` |
| 请求体 | `{"stat_date":"2026-12-16"}` |
| 日期 | 只能为已结束的统计日，最晚昨天 |
| 返回 | `code`、`msg`、`data`；`data` 中包含多个平台 |
| 超时 | 30 秒 |

后端按返回记录的 `platform` 保存，不把该接口返回的全部数据统一标为黄芽平台。日期或记录标识不符合预期时，不标记为成功。

### 调度

- 启动：自动补历史缺口，并刷新最近 7 个统计日。
- 每日北京时间 **02:00**：补漏并刷新最近 7 个统计日。
- 每小时 **:15**：只重试缺失或失败日期。
- `HUANGYA_SYNC_START_DATE` 可指定起点；未指定时，根据现有非 2048 业务数据和黄芽同步记录推导起点，均为空时从昨天开始。

## 3. 2048 日报接口

| 项目 | 当前实现 |
| --- | --- |
| 方法 | `GET` |
| 地址 | `https://mdaiapi.2346dv1m.work/api/v1/partner/short-drama/daily-report` |
| 鉴权 | 服务端请求头 `Authorization: Bearer <令牌>` |
| 查询参数 | `startDate`、`endDate`，格式 `YYYY-MM-DD` |
| 请求日期 | 当前每次查一个统计日，开始和结束日期相同 |
| 返回 | `code` 为 `200`，`data` 为记录数组 |
| 日期时区 | 北京时间 UTC+08:00，最晚昨天 |
| 单次请求超时 | 90 秒 |

请求示例（省略令牌）：

```http
GET /api/v1/partner/short-drama/daily-report?startDate=2026-12-16&endDate=2026-12-16
Authorization: Bearer <从服务端环境变量读取>
Accept: application/json
```

供应商允许单次最多查询 31 天，当前实现采用逐日查询，便于逐日补漏、重试及事务提交。最新 URL 实际返回英文字段，代码同时兼容文档中已映射的中文字段。

### 调度和历史补漏

- 启动：补齐起点至昨天的缺失/失败日期，同时刷新最近 **8 个统计日**。
- 每日北京时间 **03:00**：补漏并刷新最近 8 个统计日，覆盖延迟产生的 D1/D7 留存数据。
- 每小时 **:35**：只处理缺失/失败日期，不主动刷新已成功的历史日期。
- 起点通过 `PARTNER2048_SYNC_START_DATE` 指定；未指定时，从本地最早业务日期或 2048 同步记录开始，空库从昨天开始。
- 起点以前的历史不会自动查询；如需要更早数据，应配置起点，并确认供应商有对应历史数据。
- 供应商成功返回空数组也会记为成功，避免反复把无播放记录日期判断为缺口。最近 8 天仍按每日刷新规则重查。
- 单个日期失败时暂停本轮后续日期，已提交的日期保留，后续小时任务继续补漏。
- 同一后端进程内手动同步与自动同步互斥，自动任务重叠时跳过；多副本或多个独立命令进程不共享该锁。

### 503 重试和限频

对方建议避开 02:00 高峰，改为 03:00 拉取；报表生成期间可能返回 503。

1. 收到 HTTP **503**，等待 **10 秒**后重试相同 GET、相同统计日。
2. 最多重试 **3 次**，即总共最多 **4 次请求**。
3. `Retry-After` 为 11–300 秒的整数时，采用该更长等待时间。
4. 重试仍失败则写入失败状态，下次小时补漏再次尝试。
5. HTTP 429 不立即循环请求，记录失败，留给后续补漏。
6. 同一进程逐日拉取之间至少间隔 **6 秒**，503 重试至少间隔 10 秒，控制在供应商每分钟 12 次的限制内。不要同时启动多个手动同步进程。

**03:00 是每日定时刷新时间，不是全天唯一调用时间。启动补漏、小时补漏及手动同步也可能调用接口。**

## 4. 入库与统计口径

### 统一明细表

数据库为 `short_drama`，明细表为 `drama_stats`。

唯一键：

```text
platform + drama_id + stat_date
```

- 首次拉取插入，再次拉取覆盖指标，不进行重复累加。
- 保留首次创建时间 `created_at`，更新最后同步时间 `updated_at`。
- 一天的数据与该天成功同步状态在同一事务中提交。
- 入库成功后清理 Redis 缓存；缓存清理失败记录日志，不撤销已提交数据。

### 2048 主要字段

| 接口英文字段 | 数据库列 | 含义 |
| --- | --- | --- |
| `platform` | `platform` | 固定为 `2048` |
| `drama_id` | `drama_id` | 转为字符串保存 |
| `drama_name` | `drama_name` | 短剧名称 |
| `stat_date` | `stat_date` | 指标所属统计日 |
| `play_count` | `play_count` | 播放次数 |
| `uv` | `uv` | 日独立用户数，不是跨日去重用户数 |
| `follow_count` | `follow_count` | 追剧人数 |
| `avg_watch_second` | `avg_watch_second` | 平均观看秒数 |
| `complete_rate` | `complete_rate` | 完播率 |
| `jump_rate` | `jump_rate` | 跳出率 |
| `d1_retention_rate` | `d1_retention_rate` | D1 留存率 |
| `d7_retention_rate` | `d7_retention_rate` | D7 留存率 |
| `recommend_convert_rate` | `recommend_convert_rate` | 推荐转化率 |
| `buy_count` | `buy_count` | 购买次数，接口未提供则为 NULL |
| `d1_comment_count` | `d1_comment_count` | 请求时“昨日评论”窗口，见下方说明 |
| `d7_comment_count` | `d7_comment_count` | 请求时“近七日评论”窗口，见下方说明 |

- 百分比字符串如 `36.70%` 保存为数值 `36.7`，不是 `0.367`。
- 2048 接口中的缺失指标保留 SQL `NULL`，不人为补为 0。这里指数据库存储；现有看板模型/图表不保证所有位置都区分 NULL 与 0。
- `购买率` 与 `buy_count`（购买次数）不是同一指标，不将购买率错误映射为次数。
- 2048 文档说明评论值属于**发起请求时的昨日/近七个完整自然日**，不是每条历史记录日期的评论值。因此仅拉昨天时写入评论；补历史新增行时评论为 NULL，历史刷新时保留之前在有效日采集的评论，不用当前窗口覆盖。
- 自动刷新仅覆盖最近 8 个统计日；更早已成功日期如供应商修正数据，需要手动同步或调整刷新策略。

### 平台名称映射

平台编号保留在数据库中，展示名称在 `internal/models/platform.go` 映射：

| 编号 | 名称 |
| --- | --- |
| 119 | 黄芽短剧(App) |
| 131 | 黄芽短剧 PC 站 |
| 028 | 蜜桃短剧 |
| 116 | FAN剧 |
| 072 | 拼好片 |
| 073 | 毛豆AI短剧 |
| 123 | 青楼AI |
| 101 | 艳遇 |
| 092 | porncn |
| 046 | 草榴短 |
| 078 | 红果短剧 |
| 2048 | 2048（直接显示编号） |

未知平台显示原编号，不臆造名称。

## 5. 共用同步状态表

`sync_records` 通过联合主键 `source + stat_date` 区分数据源，避免同一天的两类接口互相覆盖：

| 字段 | 说明 |
| --- | --- |
| `source` | `huangya` 或 `2048`；这是接口来源，不是业务平台编号列表 |
| `stat_date` | 统计日 |
| `status` | `success` / `failed` |
| `row_count` | 成功时返回的记录数，包含 0 条 |
| `last_error` | 失败原因 |
| `updated_at` | 最后更新时间 |

旧同步记录迁移为 `source = 'huangya'`，保留原记录。不存在 `partner2048_reports`、`partner2048_sync_records` 两张平台专用表，也不留存原始响应副本。

## 6. 配置与手动操作

2048 在服务端 `.env` 中配置以下变量：

| 变量 | 作用 |
| --- | --- |
| `PARTNER2048_API_URL` | 完整日报 URL；Compose 默认已设置为最新地址 |
| `PARTNER2048_REPORT_TOKEN` | 单独提供的 Bearer 令牌；未配置则不执行自动拉取 |
| `PARTNER2048_SYNC_START_DATE` | 可选历史起点，如 `2026-12-12` |
| `HUANGYA_SYNC_START_DATE` | 黄芽历史起点，与 2048 分开 |

修改 `.env` 后重新创建后端，使环境变量生效（仅 `restart` 不会加载新的环境变量）：

```bash
docker compose up -d backend
```

修改 Go 代码后构建并部署：

```bash
docker compose up -d --build backend
```

手动同步 2048 指定已结束的统计日：

```bash
docker compose exec -T backend ./shortdrama sync-2048 2026-12-16
```

黄芽单日手动同步通过管理员接口 `POST /api/huangya-sync?stat_date=YYYY-MM-DD`；需要有效管理员会话、同源请求及 `X-Requested-With: Dashboard`，不要绕过鉴权。

查看后端同步日志：

```bash
docker compose logs --tail 100 backend
```

不要把令牌放在浏览器代码、URL 查询参数、命令示例、日志或 Git 中；不要分发包含真实令牌和密码的本机 `.env`。生产环境还应收紧数据库端口和配置访问权限。

## 7. 数据库核对 SQL

2048 按日汇总：

```sql
SELECT platform, stat_date, COUNT(*) AS row_count,
       SUM(play_count) AS total_plays, SUM(uv) AS daily_uv_sum
FROM short_drama.drama_stats
WHERE platform = '2048'
GROUP BY platform, stat_date
ORDER BY stat_date;
```

查看明细：

```sql
SELECT *
FROM short_drama.drama_stats
WHERE platform = '2048'
  AND stat_date = '2026-12-16'
ORDER BY play_count DESC;
```

查看补漏进度及失败原因：

```sql
SELECT source, stat_date, status, row_count, last_error, updated_at
FROM short_drama.sync_records
ORDER BY source, stat_date;
```

确认没有重复业务键：

```sql
SELECT platform, drama_id, stat_date, COUNT(*) AS duplicate_count
FROM short_drama.drama_stats
GROUP BY platform, drama_id, stat_date
HAVING COUNT(*) > 1;
```

## 8. 代码位置

以下为相对于项目根目录的路径：

| 文件 | 职责 |
| --- | --- |
| `internal/integration/huangya/client.go` | 黄芽 POST 请求与响应解析 |
| `internal/integration/huangya/sync.go` | 黄芽字段转换 |
| `internal/integration/partner2048/client.go` | 2048 GET、鉴权、503 重试、字段校验及转换 |
| `internal/service/partner2048.go` | 2048 历史补漏、事务入库、状态及缓存处理 |
| `internal/service/scheduler.go` | 两类接口定时任务、黄芽补漏与启动同步 |
| `internal/database/db.go` | 数据库连接、迁移及通用写入 |
| `internal/models/models.go` | 业务模型与共用同步记录模型 |
| `internal/models/platform.go` | 平台编号到显示名称的映射 |
| `docker-compose.yml` | 服务端环境变量及时区环境配置 |

验证时采用临时检查，不在项目内保留测试数据或临时测试脚本。
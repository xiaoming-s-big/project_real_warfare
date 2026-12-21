# 外部爬虫数据（本地开发）

入口：`http://localhost:8081` → 管理员登录 → 模块「外部数据」。当前仅管理员可访问，普通账号不继承外部数据访问权限。

## 数据结构

- `external_batches`：来源、统计截止时间、导入剧目及评论条数。
- `external_dramas`：批次内的剧目信息与指标，唯一键 `(batch_id, video_id)`。
- `external_comments`：批次内的评论明细，唯一键 `(batch_id, comment_id)`。

外部表与 `drama_stats`、`sync_records` 分开，不覆盖内部黄芽或 2048 数据。所有上游 ID 均按字符串保存。

不导入：采集覆盖率、统计完整性、采集状态、分页状态、错误、无效时间数、未来时间数、请求页数、接口评论总数、实际采集评论数、发现分类。

保留主表的剧名、标签、评分、累计播放量、累计评论数、上线时间、集数、最新评论时间、24h/3天/7天新增评论、热度和统计截止时间，以及评论 CSV 的十个业务字段。缺失评分为 NULL，前端显示「—」。

## 导入 CSV

首次使用或修改后端后，在项目目录执行：

```powershell
Set-Location 'D:\walloutside\数据看板'
docker compose build backend
```

下面命令将原始文件目录只读挂载到一次性导入容器，不把 CSV 复制到项目或公开目录。`h5` 为本批数据的来源标识，其他网站请使用不同来源标识：

```powershell
docker compose run --rm --no-deps --volume 'D:\Solbit\Solbit\Datebase\h5_full_site_realtime_results\20261217_130827_029632:/import:ro' backend ./shortdrama import-external h5 /import/full_site_master_data_20261217_1308.csv /import/full_site_comments_detailed_20261217_1308.csv
docker compose up -d --no-deps backend
docker compose exec -T nginx nginx -s reload
```

导入命令只迁移数据库并导入文件，不启动供应商同步、Kafka、HTTP 服务，不需要 Redis。正常 Web 后端启动仍遵循项目原有同步调度。

要求 CSV 为 UTF-8（支持 BOM）、标准 CSV 引号转义。逗号和换行评论通过 CSV 解析器读取，不能用字符串按逗号拆分。主表必须属于同一个统计截止时间；评论的视频 ID 必须存在于主表。格式错误会使本次导入事务整体回滚，不留下半批数据。

相同来源、相同截止时间重复导入，会在事务内替换该批次，避免重复计数；不会删除其他批次。应同时提供一对完整文件，不要用局部评论文件覆盖同一批次。保留原始文件可用于恢复该批次。

CSV 无时区的评论/上线时间按北京时间解释。运行环境应使用北京时间（Docker 镜像已设置 `TZ=Asia/Shanghai`）；主表截止时间支持带 `+08:00` 的微秒时间。

## 展示与指标口径

- 批次切换，按剧名/视频ID/标签搜索。
- 汇总卡片与搜索范围保持一致，只计算当前批次，不把多次累计快照相加。
- 排行榜支持按累计播放量、评论数、24h/3天/7天新增评论、热度、上线时间降序排列。
- 点击剧名查看评论分页及近30天每日评论分布；分布仅统计导入的评论明细，按北京时间分组，截止到所选批次统计时间。
- 新增评论计数来自主表，不推断播放增量、UV、留存率或收入；单次播放快照无法提供真实每日播放趋势。
- 网页查询为只读 API，不提供任意文件路径读取或公开上传入口。所有外部查询继承登录校验并额外要求管理员权限；评论内容用 `textContent` 渲染。

接口：`GET /api/external/batches`、`GET /api/external/dramas?batch_id=...`、`GET /api/external/comments?batch_id=...&video_id=...`。分页默认20条，最大100条；排序字段使用白名单。

本地示例文件包含925条剧目、33673条评论，统计截止北京时间2026-12-17 13:08:27。此功能目前不包含自动监控爬虫目录或定时导入。
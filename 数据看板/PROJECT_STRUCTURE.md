# Short-V 数据分析看板项目结构规范

本项目采用标准的 Go 语言项目分层架构，旨在提高代码的可维护性、可扩展性及可测试性。以下是重构后的项目结构及其各目录的功能说明。

## 1. 项目目录结构

```text
数据看板/
├── main.go                 # 项目入口，负责配置加载、数据库初始化及路由注册
├── .env                    # 环境配置文件
├── Dockerfile              # Docker 镜像构建配置
├── docker-compose.yml      # Docker 容器编排配置
├── public/                 # 静态资源目录 (原 frontend/)
│   ├── index.html          # 前端主页面
│   ├── app.js              # 前端交互逻辑
│   ├── style.css           # 页面样式
│   └── (logo.png 等)       # 静态图片、图标等资源
├── internal/               # 内部私有代码 (不可被外部项目引用)
│   ├── app/
│   │   └── test/           # 存放排查脚本等非工具类测试代码
│   │       └── check_discrepancy.go # 数据一致性排查工具
│   ├── integration/        # 集成层 (适配 40+ 平台推送与拉取)
│   │   └── huangya/         # 黄芽系统适配逻辑 (Client & Adapter)
│   ├── handlers/           # 控制器层：处理 HTTP 请求
│   ├── service/            # 业务逻辑层：核心计算与通用持久化 (SaveDramaStats)
│   ├── models/             # 模型层：数据库表结构定义
│   ├── database/           # 基础设施层：数据库连接池
│   └── config/             # 配置管理层
├── cmd/                    # 命令行工具
│   └── sync-tool/          # 独立运行的同步工具 (您喜欢的独立 main 入口)
│       └── main.go         # 支持手动触发各平台同步
├── scripts/                # 开发辅助脚本 (如 Mock 数据生成)
└── 各系统测试数据/         # 原始测试 CSV 及字段对照表文档
```

## 2. 核心链路逻辑说明

### 2.1 数据持久化逻辑 (Data Persistence)

系统采用 **“拉取式同步” + “推送式同步”** 双重机制，确保数据的实时性与准确性：

1. **外部拉取**：通过 `internal/externalcall` 中的客户端调用黄芽 HTTP API。
2. **本地入库**：数据拉取后，通过 `internal/service` 中的同步服务，采用 **Delete-then-Insert** 模式（先按日期删除旧数据，再插入新数据）写入本地 MySQL 库。
3. **实时消费**：Kafka 消费者持续监听推送消息，实时更新本地数据库。

### 2.2 前端展示逻辑 (Frontend-Backend Interaction)

前端看板不直接访问外部系统，而是通过后端接口查询 **本地持久化库**：

1. **前端请求**：`public/app.js` 发起 Fetch 请求到后端 API（如 `/api/summary`, `/api/dramas`）。
2. **后端查询**：`internal/handlers` 接收请求，调用 `database` 连接池对本地库执行 SQL 聚合查询（Sum/Avg）。
3. **缓存优化**：对于高频访问的汇总数据，后端会优先从 **Redis 缓存** 中读取，若缓存失效则查询 MySQL 并回填。
4. **最终展示**：后端返回标准 JSON 响应，前端通过 Chart.js 等工具渲染看板图表。

## 3. 规范化要点

- **根目录精简**：只保留必要程序入口及容器化配置文件。
- **职责分离**：外部调用代码（ExternalCall）与内部业务（Service）完全解耦。
- **测试归档**：临时脚本与对比工具统一收纳，不干扰核心业务代码目录。
- **静态隔离**：所有前端静态资源统一由 `public/` 目录托管。

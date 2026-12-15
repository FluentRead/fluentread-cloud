# 本地开发与贡献指南

欢迎参与 **FluentRead Cloud** 的开发、安全加固、控制台体验优化与文档共建！

---

## 1. 环境准备

- **Go 1.23+**（纯 Go SQLite 驱动，支持 `CGO_ENABLED=0`，无需额外安装数据库服务）
- **Node.js 22+** 与 **npm**（用于构建内置 Web 控制台 `web/` 与官网文档站 `docs/`）
- **Docker**（可选，用于验证多阶段容器镜像构建）

---

## 2. 仓库目录结构

```text
fluentread-cloud/
├── cmd/server/                 # 进程入口、HTTP 生命周期管理、优雅停机与后台 GC 协程
├── internal/
│   ├── config/                 # 环境变量/CLI 解析、优先级规则与 prod Fail-Fast 校验
│   ├── domain/                 # 领域模型、槽位白名单与统一 API 错误定义
│   ├── httpapi/                # Go 1.23 ServeMux 路由、客户端与管理后台 Handler、CORS 与安全响应头
│   ├── mailer/                 # console、stub、SMTP (STARTTLS/TLS) 与 Resend 发信实现
│   ├── service/                # OTP/JWT/Refresh 轮转、密文信封校验、统计分析与限流器
│   └── store/
│       ├── store.go            # 存储层接口契约
│       └── sqlite/             # SQLite 实现、安全 Pragma、幂等迁移与原子事务
├── web/                        # 内嵌于 Go 二进制的 Vue 3 + Tailwind CSS 公开状态页与管理控制台
├── docs/                       # VitePress 官方主页与中英文双语文档站
├── test/integration/           # 端到端黑盒 HTTP 集成测试套件
├── .github/workflows/          # GitHub Actions CI 测试与 GitHub Pages 自动部署
├── Dockerfile                  # 加固多阶段非 root 容器镜像
├── docker-compose.yml          # 生产自托管编排配置
└── Makefile                    # 开发、构建、测试与竞态检查快捷命令
```

---

## 3. 常用开发与验证命令

### 后端与内嵌 Web 控制台

```bash
# 安装并构建内嵌 Web 控制台资源（生成 web/dist）
make web-install
make web-build

# 启动本地开发服务（127.0.0.1:8787，./data/dev.db，OTP 直接打印到终端）
ADMIN_TOKEN=dev-admin-token-change-me make dev

# 如需前端热更新开发（可配合后端代理）：
make web-dev
```

### 静态检查与测试套件

提交 Pull Request 前，请确保本地通过所有校验：

```bash
# Go 静态分析
make vet

# 单元测试与端到端黑盒集成测试
make test

# 带竞态检测器的完整测试套件（CI 必检）
make test-race

# Web 控制台 TypeScript 类型检查与生产构建
make web-build

# 构建单文件 Go 二进制
make build
```

### 官网与文档站（VitePress）

```bash
cd docs
npm ci

# 本地热重载预览
npm run dev

# 生产构建（会自动检查死链）
npm run build

# 本地预览构建产物
npm run preview
```

默认 `DOCS_BASE` 为 `/fluentread-cloud/`（适配 GitHub Pages 项目子路径）。如需在本地以根路径预览或部署到自定义域名，可指定：

```bash
DOCS_BASE=/ npm run build
```

---

## 4. 核心工程与安全不变量

贡献代码时，请务必坚守以下五条红线：

1. **零知识保证**：绝不期望、解析或记录用户明文设置、同步口令或密钥；对加密槽位信封的未知 JSON 字段执行严格拒绝。
2. **隐私优先日志**：绝不在日志中打印客户端 IP、邮箱明文、OTP 验证码、`Authorization` 头、JWT、Refresh Token 或请求/响应正文。
3. **密钥仅限环境变量**：所有新增密钥配置必须仅从环境变量读取，严禁暴露为 CLI Flag。
4. **SQLite 原子状态转换**：OTP 校验、Refresh 轮转、配额检查与快照裁剪、保险库重置及销号等复合操作必须在 SQLite 事务中原子完成。
5. **最小依赖原则**：优先使用 Go 标准库，避免引入不必要的第三方依赖。

---

## 5. 提交规范与 Pull Request

- 请遵循 [Conventional Commits](https://www.conventionalcommits.org/) 提交信息规范，例如：
  - `feat: add 30-day sync upload trend analytics`
  - `fix: enforce strict origin validation on admin mutations`
  - `docs: update reverse proxy trusted CIDR guide`
  - `test: add concurrent refresh token grace window race test`
- 保持每个 PR 聚焦单一逻辑变更，并附带对应的单元测试或集成测试。

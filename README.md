# 镜界 API

Go 后端，负责邮箱验证码登录、图片校验与 BOS 持久化、咨询任务编排、扣子工作流调用和用户隔离的历史记录 API。

开发环境默认使用本地存储；生产环境必须设置 `STORAGE_DRIVER=bos` 以及完整的 BOS 配置。AK、SK 只存在于服务端环境变量，不得进入客户端或 Git。

```bash
go test ./...
go run ./cmd/api
```

服务启动时自动初始化 MySQL 的用户、验证码、会话和咨询任务表。`DATABASE_DSN` 必须启用 `parseTime=true`。验证码最多尝试 5 次，同一邮箱一分钟内只能发送一次，同一来源 IP 每小时最多申请 10 个有效验证码。

上传、创建咨询、查询列表与查看详情均要求 Bearer 会话；咨询记录始终按当前用户隔离。生产部署可使用仓库内 `compose.yaml`，并在 `.env` 中设置独立的 MySQL 用户密码和 Root 密码。

前后端一起部署到群晖 NAS 请使用 `compose.nas.yaml`，操作步骤见 [NAS 部署说明](docs/nas-deployment.md)。

## 本地联调

已下载生产配置时，可通过 `compose.local.yaml` 加载其中的 BOS、扣子和 SMTP 配置。该配置会覆盖生产数据库地址，使用独立的 `mirrora-local` MySQL 容器和数据卷；API 仅监听本机 `127.0.0.1:8080`，MySQL 不映射到宿主机端口。

先启动 Docker Desktop，在服务端目录执行（将路径换成实际文件路径）：

```bash
MIRRORA_ENV_FILE=/absolute/path/production.env docker compose -f compose.local.yaml up -d --build --wait
```

在客户端目录另开终端启动 H5；显式设置空的资源域名，让开发环境使用本地静态资源：

```bash
VITE_ASSET_BASE_URL= VITE_API_BASE_URL=/api pnpm dev:h5 --host 127.0.0.1 --port 5173 --strictPort
```

打开 `http://127.0.0.1:5173/`。本地数据库从空库开始，需使用邮箱验证码重新登录。上传图片、运行咨询和发送验证码仍会调用配置中的真实 BOS、扣子和 SMTP 服务。

停止后端容器时不删除本地数据卷：

```bash
MIRRORA_ENV_FILE=/absolute/path/production.env docker compose -f compose.local.yaml stop
```

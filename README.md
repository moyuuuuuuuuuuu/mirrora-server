# 镜界 API

Go 后端，负责邮箱验证码登录、图片校验与 BOS 持久化、咨询任务编排、扣子工作流调用和用户隔离的历史记录 API。

开发环境默认使用本地存储；生产环境必须设置 `STORAGE_DRIVER=bos` 以及完整的 BOS 配置。AK、SK 只存在于服务端环境变量，不得进入客户端或 Git。

```bash
go test ./...
go run ./cmd/api
```

服务启动时自动初始化 MySQL 的用户、验证码、会话、咨询任务和限流表。`DATABASE_DSN` 必须启用 `parseTime=true`。验证码最多尝试 5 次，同一邮箱一分钟内只能发送一次，同一来源 IP 每小时最多申请 10 次验证码，另有全局每小时 100 次上限。计数独立保存，消费验证码或发送失败不会重置。密码和验证码登录共享 IP、邮箱及全局尝试限制。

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

## 上线行为

使用 Go 1.26.8 工具链。创建咨询支持 `request_id`：同一用户、同一请求内容的重试返回原记录；更改内容后复用 ID 返回错误。配额与任务领取在 MySQL 事务中处理，跨进程共享。默认滚动 24 小时每用户 10 次、全局 100 次，失败也计入；每用户最多一个待处理任务，全局待处理最多 50 个、同时执行两个。配置变量见 `.env.example`。

仅重新领取 `queued` 任务；`running` 任务不自动重跑，超过 11 分钟记为中断。单次执行最多 9 分钟，避免重启后重复付费。修改密码会撤销该用户所有会话，客户端要求重新登录；事务内再次检查密码，防止并发旧密码登录绕过撤销。

上传接受完整可解码的 JPEG、PNG、WebP，最多 8192 像素边长、2000 万像素，文件上限由 `MAX_UPLOAD_MB` 控制。工作流结果下载只允许公网 HTTPS，所有跳转与最终连接地址均校验，不使用运行时代理。`avatar/`、`uploads/`、`result/` 私有存储，返回 20 分钟签名链接，咨询输入只接受当前用户上传的图片。详情接口刷新签名；数据库存储不带签名的地址。本地开发签名密钥每次启动生成，旧链接重启后失效。

`/healthz` 检查 MySQL 连接，失败返回 503。BOS 模式启动前还会创建并删除一个无个人信息的探测对象，确认原生域名及配置域名都拒绝匿名访问。健康状态不能证明 SMTP 和扣子可用，仍需部署后的实际验收。

## 隔离测试

`go test ./...` 运行单元测试。SQL 集成测试仅接受数据库名为 `mirrora_fix_test` 的 `TEST_DATABASE_DSN`，并创建、删除独立临时数据库；必须使用可丢弃的 MySQL 测试容器，不能使用生产凭据。示例命令：

```sh
TEST_DATABASE_DSN='root:local-test-fixture@tcp(test-db:3306)/mirrora_fix_test?parseTime=true' go test -race ./...
go vet ./...
```

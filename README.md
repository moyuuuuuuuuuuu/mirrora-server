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

## 人物抠图与拍摄校正

试衣、穿搭、配饰结果在抠图后增加脸部区域保护：固定使用原始照片（主动改妆后使用最近一次妆容版本）的脸部像素，经位置、旋转、等比缩放对齐后覆盖生成结果的面部核心区域，轮廓边缘渐变，保留面部以外的新衣服和配饰。眼鼻嘴必须完全落在保护区；检测不清、多人、角度变化过大或处理失败会拦截结果，不回退到未经保护的生成图。该模式支持耳饰、项链、包袋、腕表，不支持覆盖脸部的眼镜/口罩编辑。详情见 [工作流说明](docs/coze-workflows.md)。升级须同时重建 API 与 cutout 镜像；不需要新增环境变量或迁移数据库。

Compose 新增内部 `cutout` CPU 服务，不暴露宿主机端口。API 的 `CUTOUT_URL=http://cutout:7000/remove` 由 Compose 注入；首次构建下载模型，运行时照片只在 API、内部抠图服务和既有 BOS 之间传递。单独运行 Go 时必须提供此地址才能上传 `kind=person`。

`POST /v1/assets` 的 `kind=person` 在保存前移除背景并裁去透明留白，返回私有透明 PNG；可选 `rotation`（±12°）、`perspective`（±0.2）、`auto_correct`（默认 true）。先按 EXIF 校正方向；自动水平纠偏要求画面两侧多条长竖线一致，不根据人体姿势猜测。俯仰透视为人工微调，不承诺从单张照片恢复真实三维比例。生成结果同样处理后再写入 `result/`。处理失败显式失败，不把原图冒充已抠图结果。

新上传分别保存原文件、模型底图、透明展示图和蒙版，均为私有素材。工作台须先确认底图，重新校正会从服务端原图创建新候选；历史可恢复底图与完整造型快照。此次 API 新增 `person_bases` 表及 `consultations.studio_json` 列，升级前后端须配套；详见 [底图与造型协议](docs/person-base-and-look-state.md)。已有旧记录不会自动补造原图或快照。前端内置穿搭方案使用 outfit，上传服装使用 tryon；这两种都保留当前版本的编辑关系。

抠图采用 U2Net 人物区域约束与 ISNet 精细边缘分割，CPU 串行处理并进行 alpha matting。Compose 为此服务设置 2 CPU、4 GiB 内存上限；首次构建模型下载约 355 MB，启动需完成模型与运行库初始化。模型来源和许可参见 https://github.com/danielgatis/rembg 。

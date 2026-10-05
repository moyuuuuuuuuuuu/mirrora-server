# 群晖 NAS 部署

部署 H5 网页和 Go API，数据库复用 NAS 已有的公共 MySQL 容器 `nas-mysql`。本项目不创建或管理 MySQL 容器、密码和数据卷。NAS 默认开放网页端口 `18090`，API 经 Nginx `/api/` 转发。

## 目录

直接使用已克隆的用户端目录：

```text
/volume1/docker/mirrora/
  production.env
  client/                  # 已有用户端仓库
  server/
    compose.nas.yaml
    scripts/deploy-nas.sh
```

前端构建路径默认为 `/volume1/docker/mirrora/client`，可通过 `MIRRORA_CLIENT_DIR` 指定其他绝对路径。Nginx 上游名称 `server` 与此 Compose 一致。

## 共享数据库

Go 服务加入已有的 Docker 网络 `nas-shared`，通过 `nas-mysql:3306` 连接公共 MySQL。网络名可以通过 `MIRRORA_MYSQL_NETWORK` 调整。用户端只加入本项目默认网络。

当前公共 MySQL 的宿主机映射端口为 `3307`。从 NAS 宿主机测试时使用 `127.0.0.1:3307`；容器内的 `DATABASE_DSN` 仍使用 `nas-mysql:3306`。宿主机的 `3306` 是另一入口，不能用来验证此容器的凭据。

在公共 MySQL 内为镜界准备独立的 `mirrora` 数据库，数据库账号以生产 env 中的 `DATABASE_DSN` 为准。当前 NAS 部署按用户配置使用 root。服务启动时会在选定的数据库内创建或更新表，因此不要把 DSN 指向其他项目的数据库。当前服务不会自动创建数据库或数据库账号。

在生产 env 中填写实际凭据：

```dotenv
DATABASE_DSN='mirrora:实际数据库密码@tcp(nas-mysql:3306)/mirrora?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci'
```

不要填 `127.0.0.1`，它在 API 容器内指向 API 容器本身。此 NAS 配置不使用 `.env.example` 中的 `MYSQL_DATABASE`、`MYSQL_USER`、`MYSQL_PASSWORD`、`MYSQL_ROOT_PASSWORD`；数据库连接以 `DATABASE_DSN` 为准。

## 其他配置

生产配置保存在 `/volume1/docker/mirrora/production.env`，文件权限设为 `600`，不要提交或公开。

- `PUBLIC_BASE_URL`：内网为 `http://192.168.31.192:18090/api`，正式域名为 `https://你的域名/api`。
- `ALLOWED_ORIGINS`：对应网页地址，不带 `/api`，多个地址用英文逗号分隔。
- `STORAGE_DRIVER=bos`，填写所有 BOS 项。
- 后端上传根目录固定为 `avatar`、`uploads`、`result`；前端资源使用 `releases/<发布编号>/static` 和 `releases/<发布编号>/assets`。旧的 `BOS_USER_PREFIX` 已停用。
- `COZE_API_TOKEN`：工作流令牌，并核对五个工作流 ID。
- `SMTP_HOST`、`SMTP_PORT`、`SMTP_USERNAME`、`SMTP_PASSWORD`、`SMTP_FROM`：验证码邮件配置。
- 可选 `MIRRORA_WEB_PORT=18090`、`MIRRORA_BIND_ADDRESS=0.0.0.0`。
- Go 依赖默认使用官方源 `https://proxy.golang.org,direct`，可用 `MIRRORA_GOPROXY` 覆盖。

H5 默认通过相对路径 `/api` 访问后端。设置 `VITE_ASSET_BASE_URL=https://mirrora.bj.bcebos.com` 后，部署脚本会添加唯一 `releases/<发布编号>` 前缀，构建后自动上传图片与字体再切换服务；HTML、JavaScript、CSS 留在 Web 容器中。该变量必须填写 HTTPS 根域名，不能填写上次发布的前缀。旧版本资源保留以支持回滚。

## mihomo 构建代理

在 NAS 的生产 env 中设置：

```dotenv
MIRRORA_BUILD_PROXY=http://192.168.31.192:7890
MIRRORA_NO_PROXY=localhost,127.0.0.1,nas-mysql,server,192.168.31.192
```

Compose 将代理显式传入前后端构建的 `HTTP_PROXY`、`HTTPS_PROXY`、`NO_PROXY` 参数。NAS 的默认构建网络访问宿主机代理端口会超时，因此此配置仅在构建时使用 `host` 网络，复用已验证可用的 NAS 宿主机连接；可通过 `MIRRORA_BUILD_NETWORK` 覆盖。应用运行时仍使用 Compose 项目网络及 `nas-shared`。如果改回隔离构建网络，不要把代理设为 `127.0.0.1`，并确认 mihomo 允许该网络访问。

这些参数只用于构建期间的依赖下载，不会设置成应用运行时的 HTTP 代理。基础镜像拉取由 Docker daemon/BuildKit 处理，若镜像拉取失败，需要单独检查其代理设置。配置方式参考 [Docker 官方构建代理文档](https://docs.docker.com/build/building/variables/#proxy-arguments)。

## 启动

先确认共享 MySQL 已启动、`nas-shared` 网络存在、镜界数据库及账号已创建，再在 NAS SSH 终端执行：

```sh
sudo sh /volume1/docker/mirrora/server/scripts/deploy-nas.sh /volume1/docker/mirrora/production.env
```

脚本先检查必填配置、构建两个镜像并上传本次静态资源，随后暂停旧 API、迁移并检查全部旧用户图片的私有访问权限，最后启动新容器并等待健康。构建或静态上传失败时旧服务继续运行；私有化检查失败时旧 API 保持停止，排除问题后重新执行脚本。迁移包含未被数据库引用的旧上传，文件内容及地址不变。只检查配置时在命令末尾加 `--check`，不需要 Docker 权限。配置检查不验证外部凭据和数据库连通性。

## 验收与域名

```sh
curl -f http://192.168.31.192:18090/
curl -f http://192.168.31.192:18090/api/healthz
```

健康检查覆盖 API 启动、MySQL 连通性与 Nginx 转发。还需要完成验证码登录、上传、咨询和历史查询，验证 SMTP、BOS、扣子和数据库读写。

使用正式域名时，在 DSM 反向代理中将 HTTPS 域名转发到 `127.0.0.1:18090`，配置证书和至少 600 秒的上游读写超时。更新 `PUBLIC_BASE_URL` 和 `ALLOWED_ORIGINS` 后重新执行部署脚本。DNS、路由转发按实际网络配置。

## 更新

先检查并保留前后端工作区的本地改动，再更新代码并执行部署脚本。更新前备份公共 MySQL 中的镜界数据库；如涉及表结构变化，回退代码前确认结构兼容。公共 MySQL 的生命周期由它原有的部署配置管理。

## 图片私有化与首次升级

升级前备份镜界数据库，并记录 BOS 桶策略与对象 ACL。AK 需具备用户目录的列举、写入、读取、删除探测对象及修改对象 ACL 的权限，同时能写入公开静态资源。桶策略不能授予整个桶匿名读取；公开读取只允许静态目录，用户目录 `avatar/`、`uploads/`、`result/` 必须拒绝匿名访问。若有 CDN、自定义域名或缓存层，先清除旧用户图片缓存并禁止继续公开缓存。已有永久链接曾被公开读取的副本无法通过修改 ACL 收回。

首次迁移会遍历上述三个目录，对每个对象设置 private ACL，并分别从 BOS 原生域名与 `BOS_PUBLIC_BASE_URL` 验证匿名 GET 返回 401/403。其他状态（包括 404）均无法确认私有，部署停止；不要通过放宽检查绕过桶策略或域名配置问题。迁移可能耗时，需预留 API 维护窗口。`mirror-private-assets --check` 可只读复查所有已有对象；不带 `--check` 才修改 ACL。API 每次启动还会测试新写入对象是否私有。

新的显示地址使用 BOS 原生 HTTPS 域名和 20 分钟签名，工作流输入使用 15 分钟签名。配置 BOS CORS 允许正式网页域名的 GET，以支持 H5 图片保存；失败时网页会打开图片供手动保存。小程序还需将真实 API 与 BOS 签名域名加入请求、上传、下载合法域名。上线后用自己的测试照片核对：无签名请求被拒绝、本人可显示和保存、其他账号不能提交该图片、咨询结果入库。此验证会调用真实服务并可能产生费用。

禁止用旧 API 直接回滚私有化后的部署：旧版本返回永久链接，功能与访问控制均不兼容。保留私有 ACL，优先修复前向问题；静态资源只切换到对应发布编号，不覆盖旧版文件。

## 双层代理与配额

API 的 `TRUSTED_PROXY_CIDRS` 只填写 API 实际连接的 Nginx 网络。NAS Compose 默认为 Docker 常见的 `172.16.0.0/12`；网络地址不在该范围时填写真实子网。API 没有公开宿主机端口。

若前面还有 DSM 或负载均衡，在 `MIRRORA_REVERSE_PROXY_CIDRS` 中填写 Web 容器实际看到的这些代理 IP/CIDR，使用英文逗号分隔。不要信任 `0.0.0.0/0`、`::/0` 或任意公网来源。为空时忽略外部 `X-Forwarded-For`；DSM 下的用户会共用代理 IP 的发送/登录限制。配置后从两个独立客户端验证请求来源，并确认伪造转发头不能绕过限制。

默认咨询上限为滚动 24 小时每用户 10 次、全局 100 次，每用户待处理 1 个，全局待处理 50 个，同时执行 2 个；所有已接收尝试（含失败）计数。可在 env 中设置 `.env.example` 列出的 `CONSULTATION_*` 变量。多个副本必须配置相同配额与并发值。配额是成本上限，不保证扣子侧取消后一定停止计费。

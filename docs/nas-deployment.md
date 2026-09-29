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
- 后端上传根目录固定为 `avatar`、`uploads`、`result`；前端手动上传使用 `static` 和 `assets`。旧的 `BOS_USER_PREFIX` 已停用。
- `COZE_API_TOKEN`：工作流令牌，并核对五个工作流 ID。
- `SMTP_HOST`、`SMTP_PORT`、`SMTP_USERNAME`、`SMTP_PASSWORD`、`SMTP_FROM`：验证码邮件配置。
- 可选 `MIRRORA_WEB_PORT=18090`、`MIRRORA_BIND_ADDRESS=0.0.0.0`。
- Go 依赖默认使用官方源 `https://proxy.golang.org,direct`，可用 `MIRRORA_GOPROXY` 覆盖。

H5 默认通过相对路径 `/api` 访问后端。设置 `VITE_ASSET_BASE_URL=https://mirrora.bj.bcebos.com` 后，生产构建的 `assets/` 和 `static/` 资源由 BOS 直接提供。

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

脚本检查必填配置、构建镜像，并等待网页与 API 两个容器健康。只检查配置时在命令末尾加 `--check`，不需要 Docker 权限。配置检查不验证外部凭据和数据库连通性。

## 验收与域名

```sh
curl -f http://192.168.31.192:18090/
curl -f http://192.168.31.192:18090/api/healthz
```

健康检查覆盖 API 启动与 Nginx 转发。还需要完成验证码登录、上传、咨询和历史查询，验证 SMTP、BOS、扣子和数据库读写。

使用正式域名时，在 DSM 反向代理中将 HTTPS 域名转发到 `127.0.0.1:18090`，配置证书和至少 600 秒的上游读写超时。更新 `PUBLIC_BASE_URL` 和 `ALLOWED_ORIGINS` 后重新执行部署脚本。DNS、路由转发按实际网络配置。

## 更新

先检查并保留前后端工作区的本地改动，再更新代码并执行部署脚本。更新前备份公共 MySQL 中的镜界数据库；如涉及表结构变化，回退代码前确认结构兼容。公共 MySQL 的生命周期由它原有的部署配置管理。

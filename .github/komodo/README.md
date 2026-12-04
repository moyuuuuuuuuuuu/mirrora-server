# Komodo 自动发版

发布本仓库的正式 GitHub Release（published）后，构建 linux/amd64 镜像、推送 GHCR、通知 Komodo 部署并等待容器健康检查。普通 push 和预发布版不会部署。只有标签 push 不会单独触发；请创建对应 Release。

Actions → Komodo Release → Run workflow 默认 deploy=false，只构建，用于首次初始化镜像。确认 GHCR 各组件 Package 为 Public 后，正式 Release 即可自动部署。NAS 和 Komodo 凭证不会进入镜像。

- Stack：`mirrora`。凭证来自本仓库 Secrets：`KOMODO_API_KEY` / `KOMODO_API_SECRET`，与其他项目隔离。
- 多仓库组件由 `release.json` 中的完整 40 位 commit 固定。更新前端后，把选定 commit 写入清单并提交，再在本仓库发 Release。不要把 ref 改为 main/latest。
- 部署按镜像 sha256 摘要；组件全部构建成功才会部署。并发发布串行执行，正在执行的部署不会被取消。
- NAS 保留现有 Compose 中的端口、数据目录、资源限制和外部 MySQL/Redis；增加镜像覆盖文件和发布前准备脚本。
- 不自动迁移、建表或导入数据库。含 schema 变更的版本须先按项目发布手册单独审批处理。
- 失败时查看 Komodo 对应 Update；超时不表示 NAS 已停止。先检查运行状态，再决定是否重试。
- 回退应用可在包含该流程的旧 ref 上手动 Run workflow 并设置 deploy=true；它会重新构建该版本清单，镜界静态资源使用新的隔离目录。数据库回滚须另行处理。
- 镜像记录保留为各次 Actions 的 image-* artifacts（90 天），请保留需要长期回滚的镜像 digest。

镜界：构建时为静态资源设置每次发布独立的 BOS 路径；NAS 拉取镜像后先检查现有用户图片隐私、上传该镜像对应的公开静态资源，成功后才替换容器。隐私检查只读，失败会阻止部署；不会自动修改历史对象 ACL。

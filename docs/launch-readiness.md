# 上线准备记录（2026-10-05）

本次交付包含咨询图片逐张 5 MB 限制、入队和执行前的输入检查，以及“未读取到照片”结果识别。配套用户端提交为 `9280440aa0172aef598d0547dd6509898454fb64`。服务端应使用包含本记录与 `internal/service/preflight.go` 的同一次提交，具体提交号以推送回执为准。

## 本地验证与范围

- 用户端 26 项回归测试、类型检查和 H5 构建通过。
- App、微信和抖音小程序使用 `MIRRORA_ALLOW_DEMO_BUILD=1` 完成编译回归。这些产物不能发布；正式构建仍需真实 HTTPS API、各平台 App ID，以及平台签名和合法域名配置。
- 服务端使用 Go 1.26.8，`go test ./...` 和 `go vet ./...` 通过；数据库集成测试通过 `TEST_DATABASE_DSN` 指向本地 `mirrora-local` MySQL，并创建、清理专用临时测试库。
- 部署脚本的模拟测试覆盖配置检查、构建和静态上传失败、私有化失败，以及先上传静态资源再停止旧 API 的切换顺序。模拟测试不代表 NAS 已部署。

## NAS 发布前

1. 检查 `/volume1/docker/mirrora/client` 和 `server` 的分支、提交及工作区。保留本地改动后再分别执行 `git pull --ff-only`，核对提交与本次推送回执一致。
2. 备份镜界生产数据库，记录 BOS 桶策略和对象 ACL；确认 `production.env` 权限为 `600`，内容不进入 Git、构建日志或前端产物。
3. 按 [NAS 部署说明](nas-deployment.md) 核对数据库、SMTP、BOS、五个工作流 ID、正式 URL、CORS、代理来源与配额，执行：

   ```sh
   sudo sh /volume1/docker/mirrora/server/scripts/deploy-nas.sh /volume1/docker/mirrora/production.env --check
   ```

   此命令只检查 Compose 配置，不验证外部服务凭据。
4. 对照 [工作流记录](coze-workflows.md) 核查扣子已发布版本。发型和皮肤的照片提示词修复仍记录为未发布、未验收；不能把 Git 推送视为工作流发布。使用获授权的本人测试照片完成四类咨询；试衣另外需要获授权的服装图，结果必须包含针对照片的分析和可读取的效果图。
5. 为旧图片私有化安排 API 维护窗口。确认 AK 具有迁移所需权限，用户图片目录拒绝匿名读取，清除曾公开的 CDN/自定义域名缓存。首次迁移会处理旧对象 ACL；失败时旧 API 会保持停止，不能直接回滚到返回永久公开链接的旧版。

## 执行发布与验收

完成上面的生产准备后，在 NAS 执行：

```sh
sudo sh /volume1/docker/mirrora/server/scripts/deploy-nas.sh /volume1/docker/mirrora/production.env
curl -f http://127.0.0.1:18090/
curl -f http://127.0.0.1:18090/api/healthz
```

使用实际正式域名继续验收验证码、登录、上传、咨询、历史和图片保存；验证无签名图片请求被拒绝、本人签名图片可读取、其他账号不能引用该图片。检查逐张超过 5 MB 的输入被拒绝且不调用扣子，队列/配额限制有效，错误提示可理解。真实咨询可能产生费用，应使用已授权测试素材。

保存实际前后端提交号、静态资源发布编号、容器健康状态及验收结果后，才能确认生产上线完成。

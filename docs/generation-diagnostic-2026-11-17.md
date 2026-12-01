# 2026-11-17 上衣局部编辑诊断

结论：修复了两项已证实的问题，但没有完成连续三次成功换装验收。没有放宽
8% 比例、0.10 躯干位移及人脸检查，也没有将失败任务改为成功。仅本地实现、
本地 API + BOS + 扣子真实联调；未提交、推送或部署。

## 实施与依据

1. 移除 garment_guard 中的 RBF 关节映射及膨胀手部凸包。对 11 月 14 日相同
   原始输出做消融：针织衫 face 阶段、仅分割合成阶段通过；加入手部凸包或旧
   完整处理后失败。视觉检查也发现挖洞造成袖口断裂。当前保留衣物分割、旧衣
   边缘清理、躯干部位范围约束及区域外逐像素原图保护。
2. bodyProcessor 改为读取同账号、同确认底图的 DisplayURL。原 PhotoURL 是
   暖色不透明模型输入图，而透明结果由检测器铺纯灰背景；未换装人物仅因此就
   产生最高 5.5039% 比例测量差。同一透明资产比较为 0%。这修正输入表示，
   没有改变检测算法、模型和门槛。另一种实验是把检测器铺底改成暖色，未采用；
   实验文件单独保留，当前 body_guard.py 无功能改动。
3. 上衣范围请求增加正面姿态、肘腕位置及外套保留内搭的约束。第一批西装
   原始图确实改成侧身并删掉内搭，不能称为误判。第二批西装正面及内搭改善，
   但局部袖子偏窄，合成后原手臂边缘仍外露，不能视为可交付结果。

## 真实调用

底图 `2e1e516fd3561491d6841acd`，本地测试账号 8；素材沿用
`mirrora/outputs/tryon-materials-2026-11-14/`，生成模型仍为扣子 Seedream 4.5。

| 批次 / 衣服 | 任务 ID | 成功父版本 | API 结果 |
| --- | --- | --- | --- |
| A / 西装 | 0b1061890ef024245b057c4f | 无 | body_proportions_changed |
| A / 针织衫 | 3adde606499e5b60f1b9236c | 无 | succeeded |
| A / 夹克 | bc82e58f92c6a2af25384969 | 3adde606499e5b60f1b9236c | body_proportions_changed |
| B / 西装 | dad7b06bb28ba9c2584c541a | 无 | body_proportions_changed |
| B / 针织衫 | fb82496d830279d234615672 | 无 | succeeded |
| B / 夹克 | 22585a100967a6e9e16d9e35 | fb82496d830279d234615672 | coze_image_missing |
| B 续测 / 夹克 | 1acafaf9aa64d4fba340e118 | fb82496d830279d234615672 | coze_image_missing |
| B 续测 / 西装 | 890fa014af54c1b9070754f7 | fb82496d830279d234615672 | body_proportions_changed |

A 使用袖口修正版；B 增加统一检测来源及上衣提示约束。所有调用都使用确认
底图生成，成功父版本仅用于保留编辑区之外的现有造型，失败版本没有进入父链。
没有为重复测试提升每日额度。

6 张有图片的任务都保存 raw/cutout/face/region，成功任务另有 body；逐像素
审计确认面部椭圆与确认底图一致，编辑框外 403,920 像素与本轮保护源一致。
这证明实际文件保护生效，不证明新衣物覆盖下的体型完全不变。
2 次 missing 的扣子响应 image 为空，并非本地检测拒绝；没有可保存的 raw。
原响应在本地任务 error_detail 中保留（包含执行追踪信息，不写入公开文档）。

当前区域示例仍为 y=0.17–0.62，视觉检查还发现衣领接缝可能受上边界影响。
该矩形只是测试范围，不应当作通用人物编辑框直接启用。

## 证据路径

- 前端 outputs/region-live-semantic/ablation-2026-11-17/：同输出消融、缓存、
  metrics.json、background-metrics.json、background-metrics-warm-experiment.json。
- 前端 outputs/region-live-2026-11-17/、outputs/region-live-2026-11-17-v2/、
  outputs/region-live-2026-11-17-continuation/：results.json、audit.json、comparison.jpg。
- 服务端 data/generation-diagnostics/<任务 ID>/：原始及各阶段实际图片、错误阶段。
- 服务端 data/.facecheck/ablate_region.py、background_ablation.py、audit_nov17.py：复核脚本。

audit.json 的阶段比较均使用统一透明底图，属于离线复核；A 的原始 API 结果
仍使用旧背景表示。没有覆盖历史 API 状态。原始图的检测值也受背景、衣服遮挡
和抠图影响，不能将所有比例差直接解释成真实骨骼变化。

## 扣子能力核实与剩余问题

在工作流 UI 核实：当前 Seedream 4.5 图像生成节点有提示词和 3 张参考图，
没有独立蒙版输入。官方 Doubao 图像生成插件的 seed_edit 接受 prompt 和
单张 image_url，支持积分抵扣，但无独立服装参考图/蒙版参数；本轮没有安装、
发布或宣称已接入该插件，也不能将其当成多参考图专用试衣的直接替换。

后续需要验证能约束服装轮廓和原肘腕位置的生成方案，同时解决衣领/袖口
衔接。对未改变区域可用像素证据定位检测误差，但不能以此跳过被衣服遮挡区域
的体型检查，不能只靠再加提示词或无差别重试宣称已解决。

## 代码验证

Go 全量测试（包含独立 MySQL 测试库）与 go vet 通过；最后新增的提示约束
测试及 service vet 再次通过。Python 22 项测试通过，含新增衣物不重采样、
不挖掉袖口和未编辑区域精确保留回归。本轮未改前端业务代码。

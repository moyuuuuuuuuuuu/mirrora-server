# 原位裤装分离参考工作流

本地隔离副本：mirror_lower_canvas_probe，7714252002695381034，v0.0.1（2026-12-01发布）。导入会分配新的工作流ID；MANIFEST/YAML中的模板ID不能直接作为新账号配置。

图1确认人物、图2目标衣物、图3原人物画布上的关节照片参考。可选图4 preserved_lower 必须来自配套 `/face/garment-lower-plate`：原画布尺寸/坐标、仅实际可见裤料、头脸和上衣全透明，不补造隐藏内容。旧 `/face/garment-lower-material` 的裁剪图不符合这个定位契约。

图4约束现有裤腰、门襟、按钮及衣料位置；身份、身体和姿态不取自图4。所有生成仍为扣子官方Doubao-Seedream-4.0积分插件，2K、最多一张，保留code/msg/log_id/data，非零code、空图、多图均不返回成功，没有隐藏重试。

本地prepare代码已验证可选字段缺省时三图顺序不变，存在时追加为第四图。配套接缝版已完成同底图新三轮及页面整套→上衣的真实限定样本验收，详见[验收报告](../../garment-final-acceptance-2026-12-01.md)；不能用工作流发布或API成功代替图像质量复核。普通正式工作流及production.env未切换。

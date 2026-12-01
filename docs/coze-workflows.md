# Coze workflow registry

## 2026-12-01 current local acceptance status

Latest local candidate: `mirror_lower_canvas_probe`, workflow
`7714252002695381034`, published v0.0.1, source
[preserved-lower-canvas-probe](workflows/preserved-lower-canvas-probe/MANIFEST.yml).
Optional Image `preserved_lower` now retains the parent's original canvas and
visible trouser position through `/face/garment-lower-plate`. It contains only
actual visible fabric, no face/upper layer or inferred body. The first person
and third original-pose reference remain immutable. Pair this with the new API
and cutout; do not send a cropped material to this new positioning contract.
Final local live regression is tracked in the
[acceptance report](garment-final-acceptance-2026-12-01.md); production is unchanged.

Earlier cropped-material configuration: `mirror_preserved_lower_probe`, workflow
`7714232457607987200`, published v0.0.1. Importable source is in
[preserved-lower-probe](workflows/preserved-lower-probe/MANIFEST.yml).
It uses Coze's official credit-billed Doubao-Seedream-4.0 plugin, not an external
provider account. Required references remain Image `photo_url`, `garment_url`,
`pose_reference`. Optional Image `preserved_lower` supplies the current trousers'
material only after a successful full-outfit ancestor. The immutable photo and
original-position photographic guide still supply identity/body/pose. Missing
optional material keeps the three-reference order; it does not use a model fallback.

The result adapter requires provider code zero and exactly one nonempty image.
Provider code/message/log_id/data are retained; no retries or image selection.
The earlier official three-reference wrapper is `7714216281050660898` v0.0.1.
See [official plugin diagnostics](official-plugin-2026-12-01.md),
[fixed detector and true runs](rtmpose-2026-12-01.md), and
[local composite and memory evidence](local-composite-2026-12-01.md).

API/cutout/workflow must be updated together: the new API uploads the optional
in-place lower plate using `/face/garment-lower-plate` and conditionally explains
that transparent holes are old upper-garment occlusions, not trouser design.
Every image uses RTMPose body coordinates, dedicated FaceLandmarker eye centers,
and independent MediaPipe Heavy eligibility. No per-image model/view selection
or source-point substitution; acceptance functions and limits remain unchanged.
Production configuration has not been switched. Earlier cropped-material
workflows below are retained experiments, not the current positioning contract.

### Earlier local experiments (retained history)

The dated entries below are historical contracts, not proof that their image
models still run. Current local testing uses built-in Seedream 4.0 / 2K:

- Native Image/file_id inputs: `mirror_native_file_probe`, workflow
  `7714173080424038409`, published v0.0.1.
- Clothing-only original-coordinate pose conditioning:
  `mirror_fixed_pose_tryon`, workflow `7714185098984374322`, v0.0.3.
  It adds required Image `pose_reference` to the native person/garment contract;
  The third reference preserves the immutable base's photographic detail with
  original-position joint marks (v0.0.1 skeleton, v0.0.2 gray outline are historical).
  The API uses `/body/fixed-guide`, never the reposing `/body/guide` endpoint.

These workflows are local acceptance copies. Production configuration and the
original published workflow have not been switched. One recent upper-body
batch returned three images and passed unchanged face/lower/body checks. The
next batch after the narrow-gap matte fix stopped at its first Coze Biz error
without an image. Edge QA and full-outfit body consistency remain unresolved. Do not treat this
as release approval. See [live evidence and remaining issues](native-files-2026-12-01.md)
and [deployment/rollback requirements](garment-release-and-rollback.md).
The latest Heavy detector trial still falsely rejects an unchanged lower leg;
the fresh two-round sequence stopped at that failure. See
[model evidence and photographic-reference experiment](pose-heavy-2026-12-01.md).

## Face-region protection for clothing and accessories (2026-11-14)

`outfit`, `tryon`, and `accessories` now apply a deterministic server-side
face protection pass after person extraction and before saving to BOS. This
does not add a mask input to Coze: Coze still proposes the image, but its facial
pixels are not used inside the protected core of the delivered result.

The anchor is the original prepared upload, or the latest successful `makeup`
ancestor when the user intentionally changed makeup. Clothing/accessory results
never become face anchors. Ancestors must belong to the user and the same
original-photo lineage. Hair and makeup generation themselves remain editable.

The private CPU sidecar uses [MediaPipe Face Landmarker](https://developers.google.com/edge/mediapipe/solutions/vision/face_landmarker?tab=Python)
to locate one clear face in overlapping regions of full-body photos. Only a
similarity transform (translation, rotation, uniform scaling) aligns the anchor;
there is no feature warping, skin recoloring, smoothing or face generation.
The facial oval has a narrow interior feather, with exact aligned-source RGB
in its core and unchanged generated pixels outside. Eye, nose and mouth key
points must lie entirely inside the protected core. Ears/hair/neck are outside
the facial mask, leaving earrings and necklaces editable.

Missing/multiple/small faces, excessive pose or scale changes, invalid alpha,
and service failures fail closed. Source validation runs before reserving quota
and again before generation. If output alignment fails, the consultation is
failed and no unprotected image is persisted as a result. Codes:
`face_not_clear`, `face_pose_changed`, `face_protection_failed`,
`face_protection_unavailable`. The UI retains the previous successful version.

`CUTOUT_URL` also supplies the private sidecar origin for `/face/validate` and
`/face/protect`; rebuild both API and cutout images together. These endpoints
accept bounded image bytes only, not URLs. No new public endpoint, credentials,
or database migration is required. The face model is downloaded at build time;
inference and compositing run locally. The scope is unobstructed face protection
for clothing and non-facial accessories; glasses/masks across the facial area
are not supported by this mode. Real pose changes and extreme lighting changes
are not reconstructed by this 2D compositor.

Validation completed locally: Go tests/vet with isolated MySQL, six Python
geometry/correction tests, frontend tests/type check/H5 build, and a real
three-round Coze/BOS chain (outfit -> accessories -> try-on). Pixel checks on
three prior generated samples found zero difference from the aligned original
inside the hard core and zero change to generated pixels outside the mask.
A live blank-face request returned `422 face_not_clear` before generation.
The new three-round outputs retained natural facial features and earrings in
visual review. This validates the sample and failure paths, not all poses,
occlusions or lighting. Local API and sidecar are enabled; NAS is not deployed.

## Fixed identity reference (2026-11-14)

Two independent v0.0.1 workflows preserve the old published contracts:

| Configuration | Workflow | ID |
|---|---|---|
| `COZE_IDENTITY_EDITOR_WORKFLOW_ID` | `mirror_identity_editor` | `7707913940830830611` |
| `COZE_IDENTITY_TRYON_WORKFLOW_ID` | `mirror_identity_tryon` | `7707915303938375699` |

These optional settings override the legacy routes. The editor accepts the
advisor inputs plus required `identity_url`; its image node references the
current `photo_url` followed by the original `identity_url`. Try-on accepts its
existing inputs plus required `identity_url`; reference order is current person,
garment, original identity. All image references are actually bound to the image
node, not merely mentioned in text. Skin remains unchanged.

Every generation uses the lineage's original owned upload as `identity_url`,
derived by the server and signed for 15 minutes. The parent result supplies
styling and composition only. All rounds validate both resources before quota
reservation and execution; the client cannot replace the identity with a result
URL. No new database schema is required. Prompts prioritize original facial
geometry and natural skin texture, prohibit unsolicited beautification, and
separate makeup color changes from structural facial changes. This reduces
cumulative drift but is not a pixel-level face lock or a quality guarantee.

The original here is the prepared upload (after cutout/perspective correction),
not the discarded camera background. Both workflow IDs are configured in local
ignored environment files; this does not deploy the API or environment to NAS.

Verification: Go tests and vet passed against isolated MySQL; a three-round
real BOS/Coze run (outfit -> accessories -> try-on) succeeded with private
outputs and unchanged original lineage. Visual review retained clothing and
earrings, but still showed eye/skin changes by the third round. Treat identity
anchoring as mitigation, not a complete fix for facial regeneration. Strict
preservation requires spatial edit masks or protecting original facial pixels,
which these workflows do not yet implement.

## Studio continuous editing (2026-11-14)

`mirror_studio_editor`, ID `7707868121684082697`, published as `v0.0.1`.
Set `COZE_STUDIO_EDITOR_WORKFLOW_ID` to opt hair, makeup, outfit and accessories
into this workflow. It accepts the existing advisor inputs (`photo_url`,
`gender`, `preferences`, `include_beauty`) and returns `analysis` and `image`.
Try-on remains on its separate two-image workflow; skin retains its advisor.

The workflow was cloned from the outfit advisor into a separate resource.
Its visual prompt explicitly references `{{photo_url1}}`. The system prompt
selects the edit scope from the server-prefixed preferences, preserves identity,
composition, background and non-target styling, and requests one complete image
without comparisons, panels, text or watermarks. The parser validates both JSON
fields and prefixes the single-image/preservation constraints. It no longer
forces stereotyped hair/makeup choices based on presentation. The image node
uses Seedream 5.0 Lite and the current input as its reference image.

Three real UI trials used the project's generated sample person: add silver
hoop earrings, feed that result into shoulder-length straight-hair editing,
then feed the second result into a lipstick/eyeliner refinement. All completed
with images; visual inspection confirmed single-image output and retained
clothing, earrings and hair in the following edits. This is sample verification,
not a guarantee of identity or detail preservation for every photograph.

### API lineage and BOS

`POST /v1/consultations` accepts optional `parent_consultation_id`. Without it,
the request starts from the owned uploaded `photo_url`. With it, the service
loads a successful consultation owned by the authenticated user, inherits its
original photo and sends its stored result as the actual workflow input.
Client-supplied result URLs are never trusted. The database stores the parent ID
and the original `photo_url`; list/detail responses include the parent ID.

Before quota reservation and again before execution, the result must match the
parent record's storage path and be readable, non-empty and at most 5 MiB.
The worker signs it for 15 minutes. Results remain private in BOS and are signed
for 20 minutes when returned to clients. Parent changes affect the idempotency
fingerprint. Failed, unfinished, nonexistent or foreign parents return
`422 invalid_parent_consultation` without consuming quota. Existing rows gain
an empty parent ID through the additive startup schema migration.

Local verification uses `compose.local.yaml` with a separate MySQL database.
`production.env` and `env.test` are private, ignored in both Git and Docker build
contexts. Never run against the production DSN when testing this migration.

The local API was also verified against real Coze and BOS using generated sample
images: outfit → accessories → two-image try-on. All three tasks succeeded,
retained the original photo and parent references, and saved private image
objects (anonymous GET was denied). Replaying each request ID returned the same
task. The local database schema was migrated; the NAS database was not touched.
The frontend's opt-in `scripts/test-studio-live.mjs` repeats this smoke test with
`MIRRORA_LIVE_GENERATION=1` and a local session in `MIRRORA_TEST_TOKEN`.

| Module | Workflow | ID | API status (2026-09-29) |
|---|---|---:|---|
| Hair | `ai_hairstyle_advisor` | `7690480910265663534` | Published |
| Skin | `mirror_skin_advisor` | `7690797586655838251` | Published and API-verified |
| Outfit | `mirror_outfit_advisor` | `7690798223951495194` | Published and API-verified |
| Makeup | `mirror_makeup_advisor` | `7690798562313846793` | Published and API-verified |
| 2D virtual try-on | `mirror_virtual_tryon` | `7690835626590060580` | Published |

Skin advice is explicitly non-medical; every workflow must return `analysis` and `image`. The status above was checked through the configured API token with non-person test inputs. Skin, outfit, and makeup returned API code `0` after publication; this confirms contract availability, not output quality. A real authorized-photo smoke test is still required before production.

The `tryon` module is a separate workflow and accepts `photo_url`, `garment_url`, `presentation`, `preferences`, and `adult_confirmed`. Garment scope is inferred from the reference image and optional prompt. It must not reuse `mirror_outfit_advisor`.

`mirror_virtual_tryon` v0.0.1 is published. It has not yet been smoke-tested with an authorized real-person photo and garment photo.

## Input resource preflight (2026-10-05)

Before admission and again before calling Coze, validate workflow selection,
presentation, preference length, resource ownership, and the actual stored file
size. Each input resource must be non-empty, readable, and no larger than 5 MB
(5,242,880 bytes); try-on checks the person and garment separately, not their
combined size. BOS uses authenticated object metadata; local storage uses file
metadata. Failed checks do not call Coze. Admission failures do not reserve a
consultation or consume consultation quota. Uploads for consultations enforce the
same limit, independently of the configurable avatar/upload ceiling.

## Input/output validation (2026-10-04)

The current API metadata declares `photo_url` (Image), `gender` (String),
`preferences` (String), and `include_beauty` (Boolean) for all four advisors.
Only hair accepts a user-enabled beauty option. Do not send `presentation` or
`adult_confirmed` to these advisor workflows.

Try-on v0.0.2 uses its own contract: `photo_url`, `garment_url`, `garment_type`,
`presentation`, `preferences`, and `adult_confirmed`. Send `garment_type=auto`.

A workflow API code of zero is not sufficient for a completed consultation.
Both non-empty personalized `analysis` and an HTTPS `image` URL are required.
Explicit missing-photo replies, missing images, inaccessible/non-image responses,
and storage failures must not be recorded as successful consultations. Short image
URLs may redirect; use GET and validate the actual image bytes. Streamed images
without Content-Length must also be saved to BOS before completion.

Successful responses retain the workflow ID, execution ID and debug URL in the
server-only `workflow_trace` column. Rejected workflow outputs retain response
details in `error_detail` for diagnosis. Do not log credentials or input photos.

The selected local skin consultation was checked with an authorized real-photo
rerun: this run returned personalized analysis and a reachable PNG. This does not
establish why the earlier run returned no image; its node trace was not retained.

An additional authorized hair run reproduced the missing-photo analysis while
still returning an image. The execution trace shows both `photo_url` and the
visual input `photo_url1` receiving the original URL. Its user prompt does not
reference the visual variable. The hair and skin draft prompts now explicitly
include `人物照片：{{photo_url1}}。` in accordance with the Coze LLM-node guide.
These prompt changes are not yet published or smoke-tested; do not treat the
new drafts as a verified fix to the published workflows.

## 2026-11-14：仅扣子内置能力的第二阶段

新增并发布 v0.0.1 独立工作流，不覆盖以上旧流程：

| 配置 | 名称 | ID |
| --- | --- | --- |
| `COZE_POSE_WORKFLOW_ID` | `mirror_pose_reference` | `7707933813679276051` |
| `COZE_FIXED_BASE_WORKFLOW_ID` | `mirror_fixed_base_tryon` | `7707936180414824488` |

姿态工作流输入 `photo_url`、`pose_reference`、`gender`、`include_beauty`、`preferences`，返回 `image`、`analysis`。固定底图流程沿用身份试衣的三图输入契约，通过完整造型描述决定是否使用服装参考，不接外部供应商。仍为 Seedream 5.0 Lite，并非新专用试衣模型。

业务服务加入本地身体关键点检查，脸部继续按固定锚点保护；不合格生成不得作为成功结果返回。纠姿仅生成独立待确认底图。部署时须同时升级 API 与 cutout 镜像（包含 PoseLandmarker 模型），不能只填工作流 ID。协议及能力边界见 `person-base-and-look-state.md`。

### 2026-11-14：失败输出留存与局部编辑对照（尚未通过验收）

`mirror_fixed_base_tryon` 已发布 v0.0.2：图像节点改为扣子内置 Seedream
4.5，2K 分辨率模式，取消原先固定 3:4 构图；提示词要求编辑第一张原照片，
保留取景、头身比例及未指定区域。三图输入契约和输出字段不变。姿态流程未改。
API 的完整造型指令也去掉了“还原”整个人的措辞。当前节点是参考图生成，
提示词中的“逐像素保留”仅表达要求，并不构成硬蒙版或像素不变保证。

仅本地指定验收账号可开启原始图片留存：设置
`MIRRORA_DIAGNOSTIC_USER_ID`（默认 0，关闭），Compose 将对应
`GENERATION_DIAGNOSTIC_USER_ID`、`GENERATION_DIAGNOSTIC_DIR` 传给 API。
图片保存在 `data/generation-diagnostics/<consultation-id>/`：`raw` 为扣子
下载原字节，`cutout`、`face`、`body` 为各阶段输出，`failure.json` 记录失败
阶段。失败不会删除之前的原图。文件不通过 API 暴露，也不上传公共 BOS。
诊断账号以外不保留；不要将该开关用于所有用户。测试后关闭开关；已保存的
诊断图片仍留在本地供人工检查，未配置自动清理。

本轮合成人物实测：旧工作流补跑针织衫/夹克均被身体检查拒绝；v0.0.2
西装→针织衫→夹克为 1/3 成功；进一步精简业务输入后为 0/3。
失败任务不进入后续成功版本链，因此没有取得连续三轮成功证据。
未放宽 8% 比例及 0.10 躯干位移门槛，也没有更换线上检测模型。

诊断表明生成端会重绘非目标区域，但身体检测也有不稳定性：同图降低亮度
而不改变几何，测量仍波动约 5.7%；灰度图可能报告肢体不清晰。
不能将所有 `body_proportions_changed` 归因于真实体型变形。
Heavy 检测模型仅做离线对照，因漏过人为加宽的控制样本未采用。
这不是身份保持已经解决的版本，不能凭接口成功或拦截失败宣称质量达标。

逐轮任务及原始图诊断见 `generation-diagnostic-2026-11-14.md`。

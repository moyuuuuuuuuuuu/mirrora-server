# Coze workflow registry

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

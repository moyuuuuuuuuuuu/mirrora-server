# Coze workflow registry

| Module | Workflow | ID |
|---|---|---:|
| Hair | `ai_hairstyle_advisor` | `7690480910265663534` |
| Skin | `mirror_skin_advisor` | `7690797586655838251` |
| Outfit | `mirror_outfit_advisor` | `7690798223951495194` |
| Makeup | `mirror_makeup_advisor` | `7690798562313846793` |
| 2D virtual try-on | `mirror_virtual_tryon` | `7690835626590060580` |

All four workflows are published. Skin advice is explicitly non-medical; every workflow must return `analysis` and `image`. A real authorized-photo smoke test is still required before production.

The `tryon` module is a separate workflow and accepts `photo_url`, `garment_url`, `presentation`, `preferences`, and `adult_confirmed`. Garment scope is inferred from the reference image and optional prompt. It must not reuse `mirror_outfit_advisor`.

`mirror_virtual_tryon` v0.0.1 is published. It has not yet been smoke-tested with an authorized real-person photo and garment photo.

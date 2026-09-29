# Storage layout

- User avatars: `avatar/{userID}/{yyyy}/{mm}/...`
- Consultation photos, garments and other uploads: `uploads/{userID}/{yyyy}/{mm}/...`
- AI generated images: `result/{yyyy}/{mm}/{consultationID}/...`
- Frontend public files: `static/...`
- Frontend compiled JS, CSS and fonts: `assets/...`

Backend upload rules only manage `avatar/`, `uploads/`, and `result/`. The frontend build produces `static/` and `assets/` separately for manual upload.
- Local storage is development-only; production startup rejects an incomplete BOS configuration.

AK and SK are server-only environment values. Never expose them through uni-app variables or commit them to Git.

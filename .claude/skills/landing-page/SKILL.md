---
name: landing-page
description: What the landing-page frontend does and why. Use when working in src/services/landing-page, or on the web UI, Vue components, login or register screens, or the receipt list and form.
---

# landing-page

**What:** The whole web app, despite the name: registration, login, and the home page where receipts are added and listed. Vue 3, Vue Router and Vite. Served on port 8180 locally, and reached through nginx at http://localhost:8080.

**Why:** It is the only way a person uses the system. It holds no business rules; it calls the backend services.

## How it works

- Routes: `/` checks the token and redirects, then `/login`, `/register`, `/home`. `/about` is empty.
- `Home.vue` combines the widgets in `components/functions/`: `AddReceipt`, `ReceiptList`, `SignOut`.
- Requests go to relative URLs such as `api/receipt-manager/receipts`, so the app needs nginx in front of it. Under `npm run dev` those calls fail, because Vite has no proxy configured.
- The token is kept in a `token` cookie that JavaScript reads, and is sent as a Bearer header.

## Rules

- The components use Tailwind class names, but Tailwind is not installed, so they have no effect. Install it or replace them before doing visual work.
- The `VITE_*` variables in `deploy/local/landing-page/env` are not used by any code.
- `getCookie` is copied into several components. Move it to a shared module rather than copying it again.
- The container builds the app into the image, so code changes need a rebuild: `make close-landing-page run-landing-page`.

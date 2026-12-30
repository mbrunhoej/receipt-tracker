---
name: landing-page
description: What the landing-page frontend does and why. Use when working in src/services/landing-page, or on the web UI, Vue components, login or register screens, or the receipt list and form.
---

# landing-page

**What:** The whole web app, despite the name: registration, login, and the home page where receipts are added, edited, searched and listed with the time left on their deadlines. TypeScript, Vue 3, Vue Router, Tailwind CSS and Vite. Served on port 8180 locally, and reached through nginx at http://localhost:8080.

**Why:** It is the only way a person uses the system. The backend services have the final say on every rule; the forms repeat some of them only to give quicker answers.

## How it works

- `src/views/` has the pages: `login`, `register`, `home`. Each has an address per language, such as `/en/home` and `/da/home`. Every other path goes to home, and home goes to login without a token. A path without a language, such as `/home`, goes to the language used last (`language` cookie), else the browser's, else English. The router only checks that a token exists; when receipt-manager rejects it with 401, `HomeView` clears it and goes to `/login`.
- `src/i18n/` has every text the user sees: one map per language (`en.ts`, `da.ts`) with the same keys, which the type check enforces. The address decides the language; `LanguageSwitch.vue` links to the same page in the others. All languages of a page share one route, so switching keeps what was typed.
- `src/api.ts` makes all requests and turns failures into an `ApiError` whose `text` can be shown. The services use different error shapes, which it hides. Their reasons are in English, so `serverReasons` in the language files translates them by their exact text.
- `src/session.ts` keeps the token in a `token` cookie that JavaScript reads. It is sent as a Bearer header.
- `src/deadlines.ts` works out the status of a deadline. The date is the last valid day in the user's own calendar, and "ending soon" means 30 days or less.
- `HomeView` loads all receipts at once, so that search, filters, sorting and "show more" cover every receipt.
- A new receipt in `AddReceiptDialog` starts with today as its purchase date, which the user can change or clear. The purchase date fills in both deadlines from the user's settings, until the user changes or clears a deadline. `SettingsDialog` changes the periods.
- Files are uploaded to file-vault and then attached through receipt-manager, after the receipt itself is saved. If a file fails, the receipt stays and the user is told to edit it to try again.
- `AddReceiptDialog.vue` also edits a receipt. Files are renamed and deleted only on saving, so cancelling changes nothing. Files can also be renamed before they are uploaded, when adding a receipt too; `FileRow.vue` is the row for both. `src/fileNames.ts` keeps a known file extension out of the name being edited and adds it back. The dates of a stored receipt are never filled in automatically.
- `ReceiptFiles.vue` opens attachments. They need the token, so they are fetched, not linked to. Pictures show in a dialog through a `blob:` address; everything else is saved. Never open a file as a page: it would run with the app's rights.
- The image serves the built app with nginx on port 8080. `nginx.conf` returns the app for router paths, keeps `index.html` out of the cache, and sets a Content-Security-Policy that allows only the app's own files and `blob:` pictures.

- `metrics.js` counts the requests for Prometheus. It runs inside nginx (njs), not in the browser, and nginx serves the result on port 9090. Writing the access log calls it, so that log must stay on. It leaves the language out of the route, so `/da/home` counts as `/home`. njs lacks parts of JavaScript, such as `for...of` and spread; the image build stops on a syntax error, but a mistake in a function shows only when it runs, so run `deploy/tests/landing-page/metrics.sh` after a change. It builds and starts the image, and needs Docker and python3. The workflow runs it too, also when only the test changes.

## Adding a language

1. Copy `src/i18n/en.ts` to a file for the new language, translate it, and declare it as `Messages`, as in `da.ts`. Leave the left side of `serverReasons` as it is.
2. Add it to `messages` in `src/i18n/index.ts`. The addresses and the button follow from that.
3. Add its code to `LANGUAGES` in `metrics.js`, or its pages are counted as `other`.

## Rules

- Never write a text for the user in a component. Add it to the language files and use `t`. Keep an error or notice in a ref as a `Text`, a function that looks it up, because a string would stay in the old language after switching.
- When a service gets a new error message that a user can see, or changes one, update `serverReasons`.

- API dates are midnight UTC. Take the date with `dateOnly`, never by reading them as a local `Date`, which shows the day before west of UTC.
- Colours are defined once in `src/style.css`, each with a light and a dark value. Use those names (`text-muted`, `bg-paper`), not Tailwind's own palette.
- Show a status in words, not only by colour. Do not use `alert()`; use `MessageBox`.
- Fonts are bundled. Loading anything from another site is blocked by the Content-Security-Policy.
- Commit `package-lock.json`; the image is built from it with `npm ci`.
- `npm run dev` sends `/api` to the local nginx, so run `make run-solution` first.
- The container builds the app into the image, so code changes need a rebuild: `make close-landing-page run-landing-page`.
- The `VITE_*` variables in `deploy/local/landing-page/env` are not used by any code.

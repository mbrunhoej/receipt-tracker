---
name: config-store
description: What the config-store service does and why. Use when working in src/services/config-store, on config.yaml, or when adding or changing a system setting or a user setting such as the default deadline periods or the token lifetime.
---

# config-store

**What:** Keeps the settings of the installation and of each user. Written in Go (`net/http` and pgx). Port 8005, database `config_store`.

**Why:** Settings were spread over environment variables and receipt-manager. Here there is one place to change them, and one to ask.

## How it works

- **System settings** come from `config.yaml` in the project root (`CONFIG_FILE_PATH`). At every start the file's values replace those in the `system_settings` table; requests read the table. There is no route to change them, because the app has no administrators. A missing or invalid file stops the service.
- **User settings** are in `user_settings`. A setting that the user has not saved has the value of the system setting with the same key, so changing that also changes it for them.
- `GET /system` returns the system settings without a token. authorization-server needs the token lifetime before anyone is signed in, and file-vault asks for the storage quota at every upload.
- `GET /settings` and `PUT /settings` are the signed-in user's own. Both fields are required when saving.
- `src/settings.go` lists every setting with its key, field name and limit. `src/api.go` has the routes, `src/configuration.go` the environment variables and `config.yaml`, `src/db/` the Postgres access.
- The tables hold one row per setting, with a text value. There are no migrations, so a column per setting could not be added to later.
- A stored value that is missing or invalid gives `500` and is logged. It is never replaced by a guess.
- authorization-server asks for the token lifetime at every login, so nobody can sign in while this service is down, or upload or register.
- `src/metrics.go` has the metrics. They publish the value of each system setting, which is public anyway.

## Adding a setting

1. Add it to `src/settings.go`, in `systemSettings`, and also in `userSettings` if users can have their own.
2. Add it to `configurationFile` and `parseSystemSettings` in `src/configuration.go`, to `config.yaml`, and to the Helm values and the ConfigMap made from them.
3. Only whole numbers are supported. Another kind needs a change to `setting`.

## Rules

- Never store a secret here: `GET /system` is public. Passwords and keys stay in environment variables, and so do addresses and ports, which a service needs before it can reach this one.
- Take the owner from the validated token, never from the request.
- Never rename a key that is in use, or the stored values are lost.

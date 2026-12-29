---
name: user-manager
description: What the user-manager service does and why. Use when working in src/services/user-manager, or on registration, user accounts, username or password rules, or the users table.
---

# user-manager

**What:** Creates user accounts and looks them up. Port 8004, database `user_manager`.

**Why:** It owns who the users are, while authorization-server owns whether someone is signed in. That keeps account data in one place and lets the login service run without a database.

## How it works

- `POST /user` registers a user from form fields and stores a bcrypt hash of the password.
- `GET /user/{username}` returns the id, username and password hash. It exists so authorization-server can check a password at login.
- `GET /` returns service info and the total user count.
- Usernames: 2 to 14 alphanumeric characters, starting with a letter. Passwords: 6 to 63 characters, no spaces.
- `PasswordChange` in `request_forms.py` is unused; changing a password is not implemented.

## Rules

- The lookup route is meant for internal use only. Never build a browser feature on it, and never add the hash to another response.
- Changing its response shape breaks login in authorization-server.

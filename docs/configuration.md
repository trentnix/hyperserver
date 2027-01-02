# Configuration

The [loader](../config/load.go) uses the first `config.yaml` it finds in `.`, `config`, `../config` or `../../config`. File settings override defaults. `HYPERSERVER_` environment variables override the file, even when empty. For example, `HYPERSERVER_MAIL_PASSWORD` sets `mail.password`.

Unknown settings and invalid values stop startup. Durations need units except for `0`. Restart to apply changes. Passing `config.Config` directly skips file loading and its defaults.

`app.workingDirectory` defaults to the directory containing `config.yaml`. Relative storage, asset and TLS paths and `modules/<name>/config.yaml` resolve from there. The process directory stays unchanged.

## Provider options

Use the exact option names in YAML. In environment variables, separate names with `__` to preserve case and underscores. This sets the SQLite session table for the [blog template](../config-template.yaml).

```sh
export HYPERSERVER_HTTP_SESSION_STORES__sqlitestore__sessionTable=sessions
```

Single underscores work for lowercase options without underscores, as in `HYPERSERVER_AUTH_ACCOUNTSTORAGE_OPTIONS_CONNECTION`. Session store and `auth.services` names ignore case. `auth.accountStorage.provider` is case-sensitive.

## Signing keys

SQLite sessions and account tokens need no signing key. Sign-in requires a store with atomic rotation and revocation, such as SQLite.

For cookie sessions, generate `http.session.jwtKey` with `openssl rand -hex 32`. Use the output as text. The provider rejects keys shorter than 32 bytes and known placeholders. Anyone holding the signed cookie can read its contents.

## Registration and email

[Set up sign-in](application.md#authentication-providers) and set `auth.registrationEnabled: true` to open registration. It defaults to off. Existing users can still sign in and reset passwords.

Set `auth.registerRequiresVerification: true` to require email verification. The [blog](../cmd/web/application.go) always requires it. If delivery fails, sign in and request another link at `/auth/request/verify`. [Google-only sign-in](google-authentication.md) needs no mail service.

Mail is sent during the request without automatic retries. SMTP acceptance can precede inbox delivery. If confirmation fails, check before resending.

`auth.resetMinimumResponseTime` delays fast responses to valid, admitted reset requests. It defaults to `2s`. Set `0` to disable the delay. `mail.timeout` controls delivery separately.

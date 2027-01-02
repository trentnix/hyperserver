# Configuration

The [loader](../config/load.go) reads the first `config.yaml` in `.`, `config`, `../config`, or `../../config`. Precedence is defaults, then file, then `HYPERSERVER_` environment values, including empty values. For example, `HYPERSERVER_MAIL_PASSWORD` overrides `mail.password`. Unknown settings and invalid values stop startup. Durations require units, except `0`.

Commands load configuration at startup. Restart to apply changes. Supplying `config.Config` directly bypasses file loading and its defaults.

Module configuration files (`modules/<name>/config.yaml`) and relative storage, asset, and TLS paths resolve from `app.workingDirectory`. It defaults to the directory containing the selected `config.yaml`. This setting does not change the process directory.

Provider option keys keep their exact spelling in YAML and programmatic configuration. In the shell, export overrides before starting the app. Use `__` to preserve case and underscores in option names. This example sets the SQLite session table used by the [blog template](../config-template.yaml).

```sh
export HYPERSERVER_HTTP_SESSION_STORES__sqlitestore__sessionTable=sessions
```

Single underscores also work as separators for lowercase options when neither the provider nor the option name contains an underscore. For example, `HYPERSERVER_AUTH_ACCOUNTSTORAGE_OPTIONS_CONNECTION` sets `connection`. Provider names in session and auth maps are case-insensitive. Option names must be nonempty and cannot contain dots.

Custom providers define their own options. For example, `HYPERSERVER_AUTH_SERVICES__custom__api_key` sets `api_key` for a hypothetical authentication provider named `custom`. The blog ships with email and Google providers.

## Signing keys

SQLite sessions and account tokens use opaque random tokens and need no signing keys.

Cookie-backed sessions require `http.session.jwtKey`. Generate it with `openssl rand -hex 32`. The output is used as bytes, without hex decoding. The cookie provider rejects keys shorter than 32 bytes and known placeholders. Cookies are signed, not encrypted.

## Registration and email

The framework disables registration by default. The blog template enables it with `auth.enabled: true` and `auth.registrationEnabled: true`. Existing accounts can still log in and reset passwords when registration is disabled.

Email verification and password reset use emailed, single-use links. If an enabled provider requires verification mail, startup checks delivery configuration. Failed delivery leaves the account pending verification. The user can log in to reach `/auth/request/verify` and resend the email. [Google-only authentication](google-authentication.md) requires no mail service.

Mail is sent during the request. `auth.resetMinimumResponseTime` defaults to `2s` for admitted, valid reset submissions. It delays fast responses, not slow ones, and does not cancel delivery. Set it to `0` to disable the wait. `mail.timeout` is independent. There is no durable delivery queue or automatic retry.

Authentication requires atomic session rotation and server-side revocation. The SQLite session provider supports both. Cookie-only sessions cannot provide authentication storage. Cookie-store data is signed, not encrypted, and must not contain secrets.

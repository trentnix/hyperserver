# Google authentication

Google and email sign-in share local accounts and revocable sessions. The blog includes both providers. For your own app, [set up sign-in](application.md#authentication-providers) and import `_ "github.com/trentnix/hyperserver/auth/modules/google"`. If you supply `Options.AuthProviders`, use a named import and include `google.Provider()`.

## Configure

1. Create a web application OAuth client in Google Cloud. Configure the consent screen and obtain a client ID and secret.
2. Set `http.publicOrigin` to your site’s public address. Use HTTPS outside loopback development. Register that exact origin followed by `/auth/callback/google` as the redirect URI. For this example, register `http://127.0.0.1:8080/auth/callback/google`.
3. Merge these fields into `config.yaml`. Keep your existing session and account settings. Replace the placeholders and keep credentials out of source control.

```yaml
http:
  publicOrigin: http://127.0.0.1:8080
  formActionOrigins: [https://accounts.google.com]
auth:
  services:
    email:
      enabled: "true"
    google:
      enabled: "true"
      clientID: YOUR_CLIENT_ID
      clientSecret: YOUR_CLIENT_SECRET
```

Set `Options.ContentSecurityPolicy` so `formActionOrigins` can allow the redirect to Google. Hello and the blog already set a policy. Restart the application.

For Google alone, set `auth.services.email.enabled` to `"false"`. **Connect existing administrators to Google first.** Google sign-in works without SMTP. [Invitations](blog/readme.md#users-and-invitations) still require mail.

### Blog sign-in choices

For one account, the login page shows the methods available to that account. With multiple users or pending invitations it offers all enabled methods. Registration offers all enabled signup methods.

## First-time setup

Enable `auth.registrationEnabled`. For initial blog setup, sign up with the address in `adminEmail`. Google registration signs you in and opens Site Profile. Subsequent blog users need an invitation.

Google registration accepts Gmail and verified Google Workspace addresses. For other addresses, register and verify by email first, then connect Google. Matching email addresses never link accounts automatically.

## Existing accounts

Sign in and open **Account** (`/auth/account`). Each account can have one Google identity. Changing sign-in methods invalidates previous sessions.

- **Connect Google** keeps your existing password.
- **Add password** emails a single-use setup link to a Google-only account. Open it while signed in to that account. This requires email authentication, mail delivery and password enrollment support in storage.
- **Disconnect Google** requires a working email sign-in and password confirmation. It removes the local link. To switch Google accounts, disconnect the old one and connect the new one.

## Security and dependencies

Finish sign-in within ten minutes. Starting a second flow replaces the first. The [provider](../auth/modules/google/google.go) uses [OpenID Connect](https://developers.google.com/identity/openid-connect/openid-connect) and keeps no Google access or refresh tokens. Signing out of the application leaves you signed in to Google.

# HTTP behavior

Serve `app.Handler` from `application.New` to use the standard middleware.

## Addresses, TLS, and proxies

`http.listenHost` and `http.port` select the listener. `http.publicOrigin` sets the public address for generated links. Without it, links use listener settings and the connection’s TLS state. Set an origin behind a proxy or when generating links with a wildcard listener or port zero.

For direct HTTPS, set `http.tls.enabled`, `http.tls.certificate` and `http.tls.key`. The listener requires TLS 1.2 or newer. Arrange certificate renewal and HTTP redirects separately. Restart to reload certificates.

For one local proxy terminating HTTPS, use these settings.

```yaml
http:
  listenHost: "127.0.0.1"
  port: 8080
  publicOrigin: "https://example.com"
  trustedProxies: ["127.0.0.1/32"]
```

Restrict backend access to the direct proxy. Trusting loopback also trusts local processes. The proxy must preserve Host and origin headers and overwrite `X-Forwarded-For` with one client IP and `X-Forwarded-Proto` with `http` or `https`. Missing, malformed or multiple values from trusted peers receive 400. Other peers’ forwarding headers are ignored.

Verified forwarding controls IP limits and cookie security. `publicOrigin` alone cannot enable HTTPS or secure cookies. In a custom stack, run [proxy verification](../pkg/requestinfo/request.go) before rate limits and sessions.

The standard stack includes security headers and `http.CrossOriginProtection`. Set `http.hstsMaxAge` for HTTPS-only deployments. The default `0` omits the header and leaves existing browser policies intact.

## Responses and body limits

[Rendered pages and fragments](../pkg/components/readme.md#htmx-responses) default to `Cache-Control: no-store` and vary by `HX-Request`, `HX-History-Restore-Request` and `HX-Request-Type`. Keep this policy for personalized content. For a new public response, initialize the header map before rendering.

```go
page.Headers = map[string]string{"Cache-Control": "public, max-age=60"}
```

If the response also depends on the HTMX target, add `page.Headers["Vary"] = "HX-Target"`.

Redirect paths must start with a single `/`.

The module’s `*routing.Routes` caps body reads at 64 KiB by default. Direct mux registration bypasses this limit and inherited rate limits.

```go
routes.Handle("POST /contact", contactHandler)
routes.HandleWithBodyLimit("POST /upload", uploadHandler, 8*routing.MiB)
routes.HandleWithoutBodyLimit("POST /stream", streamHandler)
return routes.Err()
```

Check read errors before changing data. Return 413 for `*http.MaxBytesError`. [Form parsing](../pkg/components/form/request.go) separately limits decoded fields to 16 KiB and encoded queries to 64 KiB. Parser options can change field limits. Parse JSON and multipart bodies in your handler.

## Rate limits

Limits apply per client IP. Clients behind NAT share an allowance. A handler policy overrides its module policy, which overrides the application default. Each registered method and path pattern has its own counter. HEAD shares GET’s allowance.

```go
policy := ratelimit.Policy{Requests: 20, Window: time.Minute, MaxClients: 4096}
limited, err := routes.WithRateLimit(policy)
if err != nil {
	return err
}
limited.Handle("POST /submit", submitHandler)
limited.WithoutRateLimit().Handle("GET /stream", streamHandler)
return routes.Err()
```

Child scopes leave earlier routes unchanged. `WithoutRateLimit` removes only the inherited route policy. To share a budget across two routes, use one limiter.

```go
budget, err := ratelimit.New("mail", ratelimit.Policy{
	Requests: 5, Window: time.Minute, MaxClients: 4096,
})
if err != nil {
	return err
}
routes.Handle("POST /contact", budget.Handler(contactHandler))
routes.Handle("POST /resend", budget.Handler(resendHandler))
return routes.Err()
```

Each attached limiter must admit the request. An earlier limiter consumes its allowance even if a later one rejects the request. Never attach the same limiter twice.

### Application settings

```yaml
http:
  defaultRateLimit:
    enabled: true
    requests: 20
  sharedRateLimit:
    enabled: true
    requests: 120
```

Both limits default to disabled, with one-minute windows and 4,096 IPs per limiter. `defaultRateLimit` applies per route. `sharedRateLimit` runs before sessions and covers assets, logout and unmatched routes. Route overrides cannot bypass it.

Authentication submissions allow 20 requests per minute per route. `auth.rateLimit.maxClients` sets their capacity separately and defaults to 4,096. Logout skips the inherited route limit.

### Capacity and failures

When all slots are occupied, new IPs receive 429 even on their first request. Size `maxClients` for distinct IPs within a window. Rejections include `Retry-After` and plain text, including for HTMX. Logs distinguish exhausted allowances from capacity limits.

Each window starts with the client’s first admitted request. State is local to one process and resets on restart. Rate limits do not cap concurrent work.

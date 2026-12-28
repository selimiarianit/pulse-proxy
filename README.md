# pulse-proxy

Reverse proxy në Go, vetëm me standard library. Përcjell kërkesat HTTP te një upstream dhe e mbron atë me:

- **Rate limiter per-IP** (token bucket): si default 10 kërkesa në sekondë për IP, me burst 20. Mbi limit kthen `429` me `Retry-After`.
- **Circuit breaker**: pas disa gabimeve radhazi (error lidhjeje ose përgjigje 5xx) nuk e kontakton më upstream-in dhe kthen `503` me `Retry-After`. Pas kohës së rikuperimit lejon një kërkesë provë: nëse ia del, qarku mbyllet.

Kur upstream-i nuk përgjigjet, ose nuk e nis përgjigjen brenda 30 sekondash, klienti merr `502`.

## Nisja me Docker

```sh
docker run --rm -p 8080:8080 -e UPSTREAM_URL=https://go.dev ghcr.io/selimiarianit/pulse-proxy:latest
```

Pastaj, në një terminal tjetër:

```sh
curl http://localhost:8080/healthz
curl http://localhost:8080/
```

Brenda kontejnerit `localhost` është vetë kontejneri. Për një upstream në makinën tënde përdor `http://host.docker.internal:<port>`; në Linux shto edhe `--add-host=host.docker.internal:host-gateway`.

Çdo version ka edhe tag-un `sha-<commit>`, për ta fiksuar në vend të `latest`. Imazhi është për `linux/amd64`.

## Konfigurimi

| Variabla | Default | Përshkrimi |
| --- | --- | --- |
| `UPSTREAM_URL` | e detyrueshme | URL absolute `http` ose `https` ku përcillen kërkesat |
| `LISTEN_ADDR` | `:8080` | Adresa ku dëgjon proxy |
| `RATE_LIMIT_RPS` | `10` | Kërkesa në sekondë për IP; pranon edhe vlera si `0.5` |
| `RATE_LIMIT_BURST` | `20` | Sa kërkesa mund të dërgojë një IP menjëherë (të paktën 1) |
| `TRUST_PROXY_HEADERS` | `false` | Merr IP-në e klientit nga `X-Forwarded-For`; shih [më poshtë](#pas-një-load-balancer-i) |
| `METRICS_TOKEN` | bosh | Token-i që kërkon `/metrics`; bosh do të thotë pa autentikim |
| `BREAKER_FAILURE_THRESHOLD` | `5` | Sa gabime radhazi e hapin qarkun (të paktën 1) |
| `BREAKER_RECOVERY_TIMEOUT` | `30s` | Sa qëndron i hapur qarku para kërkesës provë, p.sh. `500ms`, `1m30s` |

Me një vlerë të pavlefshme proxy nuk niset dhe tregon cila variabël është gabim.

Lidhja me upstream-in respekton edhe variablat standarde `HTTP_PROXY`, `HTTPS_PROXY` dhe `NO_PROXY`.

### Pas një load balancer-i

Si default, IP-ja e klientit merret nga lidhja direkte dhe `X-Forwarded-For` injorohet. Pas një load balancer-i kjo do të thotë që të gjithë klientët ndajnë të njëjtin limit.

Me `TRUST_PROXY_HEADERS=true` përdoret IP-ja e parë e vlefshme në `X-Forwarded-For`, ose lidhja direkte nëse nuk ka asnjë. Aktivizoje vetëm nëse:

- proxy arrihet vetëm përmes load balancer-it, dhe
- load balancer-i e **mbishkruan** `X-Forwarded-For`. Nëse vetëm shton në fund të tij (p.sh. `$proxy_add_x_forwarded_for` në nginx, ose sjellja default e AWS ALB), IP-ja e parë vjen nga klienti, i cili mund ta falsifikojë dhe të anashkalojë limitin.

## Endpoint-et

| Rruga | Përshkrimi |
| --- | --- |
| `GET /healthz` | Kthen `200` dhe `ok` sa kohë proxy është gjallë, pavarësisht gjendjes së upstream-it |
| `GET /metrics` | Numri i kërkesave, gabimet dhe vonesa, në formatin Prometheus |
| Çdo gjë tjetër | Përcillet te `UPSTREAM_URL`, me të njëjtën metodë, rrugë dhe query |

`/healthz` dhe `/metrics` nuk kalojnë nga rate limiter-i.

Si default `/metrics` është i hapur për këdo që arrin portin. Nëse porti është publik, vendos `METRICS_TOKEN`; pa token-in e saktë përgjigja është `401`:

```sh
curl -H "Authorization: Bearer <token>" http://localhost:8080/metrics
```

Token-i dërgohet i pakriptuar mbi HTTP, ndaj jashtë një rrjeti të besuar përdor TLS përpara proxy-t.

## Zhvillimi lokal

Kërkon versionin e Go nga [go.mod](go.mod).

```sh
# Linux, macOS, Git Bash
UPSTREAM_URL=https://go.dev go run ./cmd/proxy
```

```powershell
# PowerShell
$env:UPSTREAM_URL = "https://go.dev"; go run ./cmd/proxy
```

Testimi:

```sh
gofmt -w .
go vet ./...
go test ./...
go test -race ./...    # kërkon cgo dhe gcc
```

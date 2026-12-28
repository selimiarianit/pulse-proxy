# pulse-proxy

Reverse proxy në Go, vetëm me standard library. Përcjell kërkesat HTTP te një upstream dhe e mbron atë me:

- **Rate limiter per-IP** (token bucket): 10 kërkesa në sekondë për IP, me burst 20. Mbi limit kthen `429` me `Retry-After`.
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
| `BREAKER_FAILURE_THRESHOLD` | `5` | Sa gabime radhazi e hapin qarkun (të paktën 1) |
| `BREAKER_RECOVERY_TIMEOUT` | `30s` | Sa qëndron i hapur qarku para kërkesës provë, p.sh. `500ms`, `1m30s` |

Lidhja me upstream-in respekton edhe variablat standarde `HTTP_PROXY`, `HTTPS_PROXY` dhe `NO_PROXY`. Limiti per-IP nuk konfigurohet me env vars; është konstante në [cmd/proxy/main.go](cmd/proxy/main.go).

## Endpoint-et

| Rruga | Përshkrimi |
| --- | --- |
| `GET /healthz` | Kthen `200` dhe `ok` sa kohë proxy është gjallë, pavarësisht gjendjes së upstream-it |
| `GET /metrics` | Numri i kërkesave, gabimet dhe vonesa, në formatin Prometheus |
| Çdo gjë tjetër | Përcillet te `UPSTREAM_URL`, me të njëjtën metodë, rrugë dhe query |

`/healthz` dhe `/metrics` nuk kalojnë nga rate limiter-i dhe nuk kanë autentikim. Nëse porti është publik, kufizo aksesin te `/metrics`.

IP-ja e klientit merret nga lidhja direkte, jo nga `X-Forwarded-For`. Pas një load balancer-i, të gjithë klientët ndajnë të njëjtin limit.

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

# UDSF

Standalone Go implementation of the basic single-record operations from 3GPP Release 17 `Nudsf_DataRepository`. Records live in memory for the lifetime of the process. The example listens on loopback and accepts HTTP/2 cleartext with prior knowledge. [3GPP TS 29.598 V17.9.0](https://www.etsi.org/deliver/etsi_ts/129500_129599/129598/17.09.00_60/ts_129598v170900p.pdf)

## Build and run

Use Go 1.26.2 or later. Run from the module root.

```sh
go build ./...
go run ./cmd -config config/udsfcfg.yaml
```

The config sets the SBI IPv4 bind address and port, plus the logging level. The bundled example uses `127.0.0.1:8000`. A Record request body can be up to 8 MiB including MIME framing. The server accepts an empty RecordMeta object or metadata containing tags. RecordMeta accepts an RFC 3339 expiry timestamp in `ttl` and an optional HTTP(S) `callbackReference`. Schema IDs return errors. GET uses ETag and Last-Modified validators. Conditional writes are evaluated atomically with the mutation. PUT and DELETE accept `get-previous=true` and return the old Record with 200 when one exists. This standalone deployment uses local endpoint configuration and in-memory storage.

## Record expiry

Add the optional `configuration.recordExpiry` section. Set `maxTTL` to a Go duration string such as `"10m"` to cap TTLs. A zero or omitted limit leaves TTL uncapped. Use `callbackOrigins` to list permitted HTTP(S) origins such as `http://127.0.0.1:9000`. An omitted list permits expiry without callbacks. HTTP origins must accept h2c. The callback receives a multipart Record and a Content-Location header. The in-memory service logs notification failures and does not persist notifications for retry.

Single-record requests accept the hexadecimal `supported-features` query parameter. This version supports zero optional feature bits. The single-record response schemas have no feature bitmask field.

## Try the API

Use a curl build with HTTP/2 support. The example creates a Record with a JSON metadata part and a binary block, retrieves it, then deletes it.

```sh
uri=http://127.0.0.1:8000/nudsf-dr/v1/lab/amf-a/records/ue-001
printf '%s\r\n' '--udsf-demo' 'Content-Id: meta' 'Content-Type: application/json' '' '{}' '--udsf-demo' 'Content-Id: context' 'Content-Type: application/octet-stream' 'Content-Transfer-Encoding: binary' '' 'example context' '--udsf-demo--' |
  curl --http2-prior-knowledge -i -X PUT -H 'Content-Type: multipart/mixed; boundary=udsf-demo' --data-binary @- "$uri"
curl --http2-prior-knowledge -i "$uri"
curl --http2-prior-knowledge -i -X DELETE "$uri"
```

| Request | Success | Missing record |
| --- | --- | --- |
| PUT | 201 with Location and the Record on creation. 204 on replacement. | Creates the Record. |
| GET | 200 with the Record. | 404 |
| DELETE | 204 | 404 |

`PUT` replaces the complete Record. A metadata-only PUT removes any existing blocks.

## Timer API

The independent `Nudsf_Timer` API follows TS 29.598 Release 17 §§5.3 and 6.2 and Annex A.3. Timers use `/nudsf-timer/v1/{realmId}/{storageId}/timers`. The first successful timer PUT creates the realm and storage in the standalone in-memory store.

| Method | Resource | Successful response |
| --- | --- | --- |
| PUT | `/timers/{timerId}` | 201 on creation, 204 on replacement |
| PATCH | `/timers/{timerId}` | 204 when all instructions apply, 200 with a report when an instruction is discarded |
| GET | `/timers/{timerId}` | 200 with the Timer |
| DELETE | `/timers/{timerId}` | 204 on stop |
| GET or DELETE | `/timers?filter=...` or `/timers?expired-filter` | 200 with matching or stopped `timerIds`, 204 with no matches |

PUT accepts JSON with an RFC 3339 `expires` timestamp and optional `metaTags`, `deleteAfter` in seconds, and `callbackReference`. PATCH uses `application/json-patch+json`. Collection `filter` takes a URL-encoded JSON comparison such as `{"op":"EQ","tag":"job","value":"cleanup"}`. Using both filters selects timers that satisfy both. Example with GNU date and curl:

```sh
collection=http://127.0.0.1:8000/nudsf-timer/v1/lab/amf-a/timers
expires=$(date -u -d '+2 minutes' +%Y-%m-%dT%H:%M:%SZ)
curl --http2-prior-knowledge -i -X PUT -H 'Content-Type: application/json' \
  --data "{\"expires\":\"$expires\",\"metaTags\":{\"job\":[\"cleanup\"]},\"deleteAfter\":60}" "$collection/job-1"
curl --http2-prior-knowledge -i --get \
  --data-urlencode 'filter={"op":"EQ","tag":"job","value":"cleanup"}' "$collection"
```

For expiry notifications, configure `configuration.timer.callbackOrigins` to permit the callback's HTTP(S) origin. The callback receives an HTTP/2 POST with a JSON Timer containing `timerId` and no `callbackReference`, and acknowledges it with 204. Omitted or zero `deleteAfter` removes the timer at expiry. A positive value retains the expired timer for searches until that many seconds have elapsed. Timer state and notifications live in the process. Failed callback attempts are logged. [TS 29.598 §§5.3, 6.2 and Annex A.3](https://www.etsi.org/deliver/etsi_ts/129500_129599/129598/17.09.00_60/ts_129598v170900p.pdf)

## Verify

```sh
go build ./...
go vet ./...
go test -race ./...
```

The SBI tests open a loopback listener and verify HTTP/2 exchanges with a real client. GitHub Actions runs the same checks on Linux.

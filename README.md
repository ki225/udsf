# UDSF

Standalone Go implementation of the basic single-record operations from 3GPP Release 17 `Nudsf_DataRepository`. Records live in memory for the lifetime of the process. The example listens on loopback and accepts HTTP/2 cleartext with prior knowledge. [3GPP TS 29.598 V17.9.0](https://www.etsi.org/deliver/etsi_ts/129500_129599/129598/17.09.00_60/ts_129598v170900p.pdf)

## Build and run

Use Go 1.26.2 or later. Run from the module root.

```sh
go build ./...
go run ./cmd -config config/udsfcfg.yaml
```

The config sets the SBI IPv4 bind address and port, plus the logging level. The bundled example uses `127.0.0.1:8000`. A Record request body can be up to 8 MiB including MIME framing. The server accepts an empty RecordMeta object or metadata containing tags. Expiry, callbacks, schema IDs, query options and conditional requests return errors. NRF integration, authentication, timers and persistent storage are outside this version.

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

## Verify

```sh
go build ./...
go vet ./...
go test -race ./...
```

The SBI tests open a loopback listener and verify HTTP/2 exchanges with a real client. GitHub Actions runs the same checks on Linux.

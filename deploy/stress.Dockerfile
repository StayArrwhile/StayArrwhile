# The stress harness's image: Go and the tools the Go tests use (ffmpeg,
# alass), as in deploy/ci.Dockerfile, without Node or the browsers.
#   make stress            (or tools/stress/run.ps1 on Windows)
# The tests run when a container starts, not while the image builds, so a
# CPU limit can be put on them. See docs/hardening-0.2.3.md.

FROM rust:1.100-alpine@sha256:18f976945a72e7862f00f6aa3b3c96e4abb0db4316dbb098498b0eb1b936c915 AS alass
RUN apk add --no-cache musl-dev
RUN cargo install alass-cli --version 2.0.0 --locked --root /out

FROM golang:1.26-bookworm@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg \
 && rm -rf /var/lib/apt/lists/*
COPY --from=alass /out/bin/alass-cli /usr/local/bin/alass
ENV CI=1 \
    STAYARR_REQUIRE_TOOLS=1 \
    GOFLAGS=-buildvcs=false
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Compile the tests once (with the race detector), so every container starts
# from a warm build cache.
RUN go build -o /usr/local/bin/stress ./tools/stress \
 && go test -race -count=1 -run '^$' ./... > /dev/null
ENTRYPOINT ["stress", "-out", "/out"]
CMD ["-n", "10"]

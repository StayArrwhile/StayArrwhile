# StayArrwhile: one image, one binary. Build from the repo root:
#   docker build -f deploy/Dockerfile -t stayarrwhile .
# Both architectures (phase 9), with buildx:
#   docker buildx build -f deploy/Dockerfile --platform linux/amd64,linux/arm64 -t stayarrwhile .
# The web app and the Go binary build on the machine's own platform (Go
# cross-compiles: no cgo); only alass and the runtime layer are per target.
# The builder's own Dockerfile frontend reads this file: a syntax directive
# at the top would pull another image to read it (tools/ci/image-pins.mjs
# refuses one that isn't pinned by digest). Nothing here needs a newer one.

# --- web ---------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:454d0b047f8c94058fee4e5c4c05c6ff84eb61989321c334cbb6f343f295a9eb AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
COPY internal/api/openapi.yaml /src/internal/api/openapi.yaml
COPY testdata/fixtures /src/testdata/fixtures
RUN npx vite build

# --- go ----------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
# The fake ffprobe (development and the e2e suite) answers with these recordings (v0.3.2).
COPY testdata/ffprobe/ testdata/ffprobe/
COPY --from=web /src/internal/webui/dist internal/webui/dist
ARG VERSION=v0.4.5
ARG COMMIT=none
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -tags webembed -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/stayarrwhile ./cmd/stayarrwhile

# --- alass (subtitle sync, phase 7) -------------------------------------
# alass rather than ffsubsync: one small static binary (about 2.4 MB) with
# no Python, numpy or pip packages (ffsubsync would add roughly 70 MB and
# only comes from PyPI), and it handles splits such as ad breaks. It isn't
# in apk, so it is built from crates.io with its published Cargo.lock
# (--locked). The musl build is static, so the CI image uses it too. The
# owner approved building it this way (phase 7). For arm64 it compiles
# under emulation on an amd64 machine (slow once, then cached).
FROM rust:1.100-alpine@sha256:18f976945a72e7862f00f6aa3b3c96e4abb0db4316dbb098498b0eb1b936c915 AS alass
RUN apk add --no-cache musl-dev
RUN cargo install alass-cli --version 2.0.0 --locked --root /out

# --- runtime -----------------------------------------------------------
# Alpine (not distroless): ffmpeg comes from apk. ffprobe finds subtitles
# inside videos, and alass calls ffmpeg to read the audio (about +120 MB).
# apk upgrade first: the base image can carry packages older than the
# branch's security fixes (v0.4.0's first Trivy scan found OpenSSL
# 3.5.9-r0, CVE-2026-124709, fixed in -r2), and apk add doesn't upgrade them.
# PACKAGES_AS_OF is the build's time (tools: build-bundle.ps1, make docker):
# a new value runs apk upgrade again, where a cached layer would keep the
# packages of the day it was made (v0.4.3's rehearsal shipped busybox
# 1.37.0-r20 and OpenSSL 3.5.9-r2 from one, with -r21 and 3.5.10-r0 out).
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
ARG PACKAGES_AS_OF=unset
RUN echo "Alpine packages as of ${PACKAGES_AS_OF}" \
 && apk upgrade --no-cache \
 && apk add --no-cache ca-certificates tzdata ffmpeg \
 && addgroup -S -g 1000 stayarr && adduser -S -u 1000 -G stayarr -h /config stayarr \
 && mkdir -p /config /media && chown stayarr:stayarr /config /media
COPY --from=go /out/stayarrwhile /usr/local/bin/stayarrwhile
COPY --from=alass /out/bin/alass-cli /usr/local/bin/alass
# The indexer definitions from Prowlarr/Indexers (by way of Jackett, GPL-2.0)
# ship as their own files with their own LICENSE and NOTICE.md, apart from
# the program (GPL-3.0), which reads them from here when it starts.
COPY indexer-definitions/ /usr/share/stayarrwhile/indexer-definitions/
ENV STAYARR_CONFIG=/config \
    STAYARR_INDEXER_DEFINITIONS=/usr/share/stayarrwhile/indexer-definitions \
    STAYARR_MEDIA=/media \
    STAYARR_PORT=6262 \
    STAYARR_BIND=0.0.0.0
VOLUME ["/config", "/media"]
EXPOSE 6262
USER stayarr
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD ["/usr/local/bin/stayarrwhile", "healthcheck"]
# Labels last, so a new version doesn't rebuild the layers above.
ARG VERSION=v0.4.5
ARG COMMIT=none
LABEL org.opencontainers.image.title="StayArrwhile" \
      org.opencontainers.image.description="Self-hosted manager for films, series and music: replaces Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT" \
      org.opencontainers.image.licenses="GPL-3.0-or-later"
ENTRYPOINT ["/usr/local/bin/stayarrwhile"]

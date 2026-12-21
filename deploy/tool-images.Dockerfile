# The images the scripts run as tools, each pinned by digest, in a file
# Dependabot reads (its docker ecosystem watches deploy/). It is never built.
#
# The scripts that run them (tools/ci/publish-images.mjs,
# tools/security/image-checks.mjs, tools/security/signing.ps1,
# tools/release.ps1) can't be read by Dependabot, so their pins used to stay
# where they were. tools/ci/image-pins.mjs (in Quick) fails when a script pins
# an image differently from deploy/*Dockerfile, or pins one no Dockerfile
# names; after a Dependabot bump, `node tools/ci/image-pins.mjs --fix`
# rewrites the scripts to match, in the same pull request.
#
# Trivy and hadolint are pinned in deploy/ci.Dockerfile, which builds with them.

FROM ghcr.io/sigstore/cosign/cosign:v3.1.7@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d AS cosign
FROM moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c AS buildkit
FROM tonistiigi/binfmt:qemu-v10.2.3@sha256:400a4873b838d1b89194d982c45e5fb3cda4593fbfd7e08a02e76b03b21166f0 AS binfmt
FROM registry:2@sha256:a3d8aaa63ed8681a604f1dea0aa03f100d5895b6a58ace528858a7b332415373 AS registry
FROM zricethezav/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f AS gitleaks
FROM anchore/syft:v1.58.0@sha256:1be4f32a53fdf0e20751603b88a26853044648089a017cc5cad7f5778a9fda03 AS syft
FROM ghcr.io/zaproxy/zaproxy:2.17.1@sha256:d0fa70b1d435b883ed66ab97f8b50a5406dc75e9fbaeef80a8884293c8f9437c AS zap
FROM coredns/coredns:1.15.0@sha256:0a9d8c8ddf34347eb59aad9a8784f0710de88d6d112726d11d271f9bc6daca26 AS coredns
FROM node:22-alpine@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a AS node
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS alpine
# Never built or run; a user other than root keeps Trivy's Dockerfile check quiet.
USER 65534

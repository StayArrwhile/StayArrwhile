# Radarr v3 contract fixtures

Each file is a representative Radarr v5 API response (values invented,
field names as Radarr returns them). `internal/app/compat_test.go` checks
that StayArrwhile's projection has at least every top-level field each
fixture has, so tools written against Radarr find what they read.

They were written from Radarr's public API documentation and its
OpenAPI description, not captured from a live install (no real *arr app
is contacted from tests). When a real capture is taken, replace the file
and keep the test green.

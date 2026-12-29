# syntax=docker/dockerfile:1

# Stage 1: build the UI bundle. The Go binary embeds ui/dist (see assets.go), so
# the bundle has to exist before the Go build — and it has to be built here
# rather than assumed present, because a fresh clone ships ui/dist empty.
# Pinned by digest; the tag the digest was resolved from is recorded on its own
# line for the reader (the `FROM` reference already carries the tag name, which
# is what Dependabot's docker ecosystem keys on to keep the digest fresh).
# node:24-bookworm
FROM node:26-bookworm@sha256:46b1474ea201f33d5e7e48161021d9951de265d886ec0e638ebfb430ac3e84be AS ui

# Corepack picks the pnpm version from the package.json in the *working
# directory* — the repo root has none, so running from /src would make it fall
# back to the latest pnpm and fail against ui/package.json's packageManager
# pin (pnpm@9.15.9). Node 25 no longer ships Corepack, so install a pinned
# release explicitly; 0.34.5 supports both the Node 24 and Node 25 base images.
# Node 25 also ships Yarn 1 shims; remove them so npm can install Corepack's
# Yarn bins without EEXIST. Work inside the ui directory so the pin is honoured.
# The download prompt is turned off so a first build never blocks waiting for a tty.
WORKDIR /src/ui
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0

# Manifest and lockfile first, so dependency install is cached across source edits.
COPY ui/package.json ui/pnpm-lock.yaml ./
RUN rm -f /usr/local/bin/yarn /usr/local/bin/yarnpkg && \
    npm install --global corepack@0.34.5 && \
    corepack enable && \
    pnpm install --frozen-lockfile

COPY ui/ ./
RUN pnpm build

# Stage 2: build the plugin binary with the bundle embedded. CGO off and a static
# binary so it can run on the distroless base.
# The digest is the manifest list golang:1.26 resolved to when this was written,
# and it is go1.26.11 — the patch the go.mod `toolchain` directive names, so
# GOTOOLCHAIN=local inside this image still satisfies go.mod.
# golang:1.26
FROM golang:1.27@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=ui /src/ui/dist ./ui/dist

RUN CGO_ENABLED=0 go build -o /plugin ./cmd/plugin

# Stage 3: the runtime image. distroless static carries no shell and no package
# manager, nonroot is uid 65532, and the binary writes nothing, so the container
# can run with a read-only root filesystem (as the Helm chart configures it).
# The digest is the manifest list gcr.io/distroless/static-debian12:nonroot
# resolves to now (checked against that repository, not distroless/static, whose
# nonroot digest is a different manifest).
# gcr.io/distroless/static-debian12:nonroot
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=build /plugin /plugin

EXPOSE 8080
USER nonroot

ENTRYPOINT ["/plugin"]

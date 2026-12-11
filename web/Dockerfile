# Build stage
#
# BUILD CONTEXT IS THE REPO ROOT, not web/:
#   docker build -f web/Dockerfile .
# The prebuild hook (web/scripts/sync-docs.mjs) stages openapi/aiforge.yaml into
# public/ so the docs portal can fetch the API reference same-origin, and it
# resolves that spec as web/../openapi. With web/ as the context there is no
# parent to resolve, and the build dies on `lstat /openapi/aiforge.yaml`.
FROM node:22-alpine AS build
# /app/web, not /app — the container layout has to mirror the repo's, or
# web/.. lands on / and the spec lookup misses. /app/openapi is the other half
# of that mirror.
WORKDIR /app/web
# Pin pnpm (docs/28 Lock Versions): unpinned `corepack enable` resolves
# whatever pnpm is latest at build time. pnpm 11 stopped reading the
# `pnpm.onlyBuiltDependencies` package.json field (moved to
# pnpm-workspace.yaml), which silently broke the esbuild postinstall step
# and failed the build non-deterministically. Pin to match local dev.
RUN corepack enable && corepack prepare pnpm@10.17.0 --activate
ENV CI=true
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY openapi/ /app/openapi/
COPY web/ ./
# Chromium powers the SEO prerender step (scripts/prerender.mjs), which snapshots
# the public landing + docs routes to static HTML for non-JS crawlers. This lands
# in the BUILD stage only — the shipped image is the nginx stage below, which
# copies just dist/, so this adds zero attack surface to the released artifact
# (Trivy scans only the runtime stage). PUPPETEER_SKIP_DOWNLOAD keeps pnpm from
# fetching a second browser; we point puppeteer at the apk chromium instead.
RUN apk add --no-cache chromium nss freetype harfbuzz ca-certificates ttf-freefont
ENV PUPPETEER_SKIP_DOWNLOAD=true \
    PUPPETEER_EXECUTABLE_PATH=/usr/bin/chromium-browser
# build:seo = vite build + prerender. Prerender is fail-soft: if chromium can't
# launch it warns and ships the plain SPA build rather than failing the image.
RUN pnpm build:seo

# Runtime stage — static files behind nginx, /api proxied to the control plane
#
# This is the only stage that ships, so its base is the whole OS attack surface
# of the image and the only one Trivy sees. Alpine 3.21 (nginx 1.27) went stale
# and failed the release gate on 37 OS-package findings — openssl, libxml2,
# libexpat, libpng, zlib — none of them ours. Bump the base rather than
# suppressing: nothing here is patchable any other way.
FROM nginx:1.31.3-alpine
COPY --from=build /app/web/dist /usr/share/nginx/html
COPY web/nginx.conf /etc/nginx/conf.d/default.conf
# 8080, not 80: the pod runs as non-root (deploy/helm/web), which can't bind
# a privileged port without an added Linux capability. Least-privilege
# beats granting NET_BIND_SERVICE.
EXPOSE 8080

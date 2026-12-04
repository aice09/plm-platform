# syntax=docker/dockerfile:1.7
# Next.js standalone output. Build context: apps/web
# Assumes next.config sets output: "standalone" and package.json pins pnpm via "packageManager".

FROM node:26-bookworm-slim AS base
ENV PNPM_HOME=/pnpm \
    PATH=/pnpm:$PATH \
    NEXT_TELEMETRY_DISABLED=1
# Node 25+ images no longer bundle corepack; keep this version in step with package.json "packageManager".
RUN npm install -g --ignore-scripts pnpm@12.26.0
WORKDIR /app

FROM base AS deps
COPY package.json pnpm-lock.yaml ./
RUN --mount=type=cache,id=plm-web-pnpm,target=/pnpm/store \
    pnpm install --frozen-lockfile --store-dir /pnpm/store

FROM base AS build
COPY --from=deps /app/node_modules ./node_modules
COPY . .
RUN pnpm build

FROM node:26-bookworm-slim AS runtime
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0
# The runtime only needs node: drop the bundled npm/corepack (smaller image, fewer CVEs to carry).
RUN groupadd --system --gid 65532 plm \
 && useradd --system --uid 65532 --gid plm --no-create-home --shell /usr/sbin/nologin plm \
 && rm -rf /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/corepack \
           /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack
WORKDIR /app
COPY --from=build --chown=65532:65532 /app/.next/standalone ./
COPY --from=build --chown=65532:65532 /app/.next/static ./.next/static
COPY --from=build --chown=65532:65532 /app/public ./public
USER 65532:65532
EXPOSE 3000
CMD ["node", "server.js"]

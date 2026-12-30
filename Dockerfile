FROM node:26.15.1-slim AS build
WORKDIR /build

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN npm install -g pnpm@12.31.0 && pnpm install --frozen-lockfile

COPY . ./
RUN node build.mjs



FROM node:26.15.1-slim
WORKDIR /app

ENV NODE_ENV=production

RUN useradd --shell /bin/false --uid 11293 --home-dir /app app
USER app:app

COPY --from=build /build/.env /build/app.js ./
ENTRYPOINT ["node", "app.js"]

FROM node:lts-slim AS build
WORKDIR /build

COPY package.json pnpm-lock.yaml ./
RUN npm install -g pnpm && pnpm install

COPY . ./
RUN node build.mjs



FROM node:lts-slim
WORKDIR /app

RUN useradd --shell /bin/false --uid 11293 --home-dir /app app
USER app:app

COPY --from=build /build/.env /build/app.js ./
ENTRYPOINT ["node", "app.js"]

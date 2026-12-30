FROM golang:1.27-bookworm AS build
WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /bot .


FROM gcr.io/distroless/static-debian12:nonroot
ENV NODE_ENV=production
COPY --from=build /bot /bot
ENTRYPOINT ["/bot"]

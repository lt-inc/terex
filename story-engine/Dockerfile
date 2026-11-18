FROM golang:1.26-bookworm AS build
WORKDIR /src
ENV GOWORK=off CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN go build -trimpath -o /story-engine ./cmd/story-engine

# ffmpeg from Debian has libass and freetype, which the captions need.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /story-engine /usr/local/bin/story-engine
COPY assets/fonts /opt/story/fonts
USER 65532:65532
ENV HTTP_ADDR=:8080 STORY_FONTS=/opt/story/fonts STORY_WORK_DIR=/work HOME=/tmp
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/story-engine", "serve"]

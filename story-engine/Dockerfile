# Built from the repository root: story-engine uses the shared terex/proto module.
FROM golang:1.26-bookworm AS build
WORKDIR /src
ENV GOWORK=off CGO_ENABLED=0
COPY proto ./proto
COPY story-engine/go.mod story-engine/go.sum ./story-engine/
WORKDIR /src/story-engine
RUN go mod download
COPY story-engine/cmd ./cmd
COPY story-engine/internal ./internal
RUN go build -trimpath -o /story-engine ./cmd/story-engine

# ffmpeg from Debian has libass and freetype, which the captions need.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /story-engine /usr/local/bin/story-engine
COPY story-engine/assets/fonts /opt/story/fonts
USER 65532:65532
ENV HTTP_ADDR=:8080 STORY_FONTS=/opt/story/fonts STORY_WORK_DIR=/work HOME=/tmp
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/story-engine", "serve"]

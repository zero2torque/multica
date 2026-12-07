#!/usr/bin/env bash
# Build the Multica images from this checkout and push them to your own
# registry, e.g. GKE Artifact Registry:
#
#   gcloud auth configure-docker us-docker.pkg.dev
#   REGISTRY=us-docker.pkg.dev/<project>/<repo> TAG=<tag> deploy/images/build-and-push.sh
#
# Environment:
#   REGISTRY    Image prefix without a trailing slash (required).
#   TAG         Image tag. Defaults to `git describe --tags --always --dirty`.
#   PLATFORM    Target platform. Defaults to linux/amd64 (the default GKE node
#               architecture; use linux/arm64 for Tau T2A node pools).
#   COMPONENTS  Space-separated subset of: backend frontend collab.
#               Defaults to "backend frontend". collab is only needed when
#               collab.enabled=true in the Helm chart.
#   PUSH        true (default) pushes to the registry. false loads the images
#               into the local Docker daemon instead (single platform only).
set -euo pipefail

cd "$(dirname "$0")/../.."

REGISTRY="${REGISTRY:-}"
if [ -z "$REGISTRY" ]; then
  echo "error: set REGISTRY, e.g. REGISTRY=us-docker.pkg.dev/my-project/multica" >&2
  echo "usage: REGISTRY=<prefix> [TAG=<tag>] [COMPONENTS='backend frontend collab'] $0" >&2
  exit 1
fi
REGISTRY="${REGISTRY%/}"

TAG="${TAG:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
PLATFORM="${PLATFORM:-linux/amd64}"
COMPONENTS="${COMPONENTS:-backend frontend}"
PUSH="${PUSH:-true}"

COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

OUTPUT_FLAG="--push"
if [ "$PUSH" != "true" ]; then
  OUTPUT_FLAG="--load"
fi

command -v docker >/dev/null 2>&1 || { echo "error: docker is not installed" >&2; exit 1; }
docker buildx version >/dev/null 2>&1 || { echo "error: docker buildx is required (Docker Desktop includes it)" >&2; exit 1; }

image_for() {
  case "$1" in
    backend) echo "multica-backend" ;;
    frontend) echo "multica-web" ;;
    collab) echo "multica-collab" ;;
  esac
}

dockerfile_for() {
  case "$1" in
    backend) echo "Dockerfile" ;;
    frontend) echo "Dockerfile.web" ;;
    collab) echo "Dockerfile.collab" ;;
  esac
}

build_image() {
  component="$1"
  image="$REGISTRY/$(image_for "$component"):$TAG"
  echo ""
  echo "==> $component -> $image ($PLATFORM)"
  case "$component" in
    backend)
      docker buildx build \
        --platform "$PLATFORM" "$OUTPUT_FLAG" \
        --build-arg "VERSION=$TAG" \
        --build-arg "COMMIT=$COMMIT" \
        --build-arg "DATE=$DATE" \
        -f "$(dockerfile_for "$component")" \
        -t "$image" .
      ;;
    frontend)
      docker buildx build \
        --platform "$PLATFORM" "$OUTPUT_FLAG" \
        --build-arg "NEXT_PUBLIC_APP_VERSION=$TAG" \
        -f "$(dockerfile_for "$component")" \
        -t "$image" .
      ;;
    *)
      docker buildx build \
        --platform "$PLATFORM" "$OUTPUT_FLAG" \
        -f "$(dockerfile_for "$component")" \
        -t "$image" .
      ;;
  esac
}

for component in $COMPONENTS; do
  case "$component" in
    backend|frontend|collab) ;;
    *) echo "error: unknown component '$component' (expected backend, frontend, or collab)" >&2; exit 1 ;;
  esac
done

for component in $COMPONENTS; do
  build_image "$component"
done

echo ""
echo "Done. Images:"
for component in $COMPONENTS; do
  echo "  $REGISTRY/$(image_for "$component"):$TAG"
done

echo ""
echo "Point the Helm chart at them, e.g.:"
echo ""
echo "  helm upgrade --install multica deploy/helm/multica -n multica -f my-values.yaml \\"
echo "    --set images.backend.repository=$REGISTRY/multica-backend \\"
echo "    --set images.backend.tag=$TAG"

if [ "$PUSH" != "true" ]; then
  echo ""
  echo "note: PUSH=false loaded the images into the local Docker daemon only."
fi

case "$REGISTRY" in
  gcr.io/*|*-docker.pkg.dev/*)
    echo ""
    echo "note: if the push was DENIED, log in again:"
    echo "  gcloud auth configure-docker ${REGISTRY%%/*}"
    ;;
esac

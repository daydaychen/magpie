# The recipes (clean's rm -rf too) name paths relative to the working
# folder, so they run only in magpie's own, known by its go.mod: run from
# another one (make -f path/to/Makefile) they would act there. make -C
# works. go.mod is read relative to the working folder, so a path with
# spaces (or a symlinked Makefile) changes nothing.
ifneq ($(shell sed -n 's/^module //p' go.mod 2>/dev/null),github.com/yetone/magpie)
  $(error run make in magpie's folder (make -C path/to/magpie), not in $(CURDIR))
endif

# A tag may hold $, ( or `, which the shell lines below would run: the
# version keeps only what a version is spelled with.
VERSION ?= $(or $(shell git describe --tags --always --dirty 2>/dev/null | tr -cd 'A-Za-z0-9._+-'),dev)
LDFLAGS  = -s -w -X main.version=$(VERSION)
# Tags every build of the binary takes. grpcnotrace: sigstore's Rekor v2
# client links gRPC, whose request tracing (golang.org/x/net/trace) renders
# its /debug pages with html/template. A reachable template Execute calls
# reflect's MethodByName with a name the linker can't know, so it keeps
# every exported method of every type it can reach. Without it (and with
# protobuf v1.36.12) the CLI is about 7.7MB smaller; the GUI's Wails
# bindings still reach such a call. magpie never runs gRPC, and nothing
# serves the /debug pages the tracing registers (lean_test.go).
LEAN     = grpcnotrace
TARGETS  = darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 android/arm64

# The GUI links the platform webview through cgo, so it is built natively.
# macOS 12 is the oldest Go (1.25 and later) runs on; Info.plist says so too.
ifeq ($(shell uname -s),Darwin)
  export CGO_CFLAGS  = -mmacosx-version-min=12.0
  export CGO_LDFLAGS = -mmacosx-version-min=12.0
endif

.PHONY: assets-pack build cli test clean

# The UI's files as one zip, embedded in place of the tree (packedassets):
# scripts, styles and svgs shrink to about a quarter, so the binary is smaller.
assets-pack:
	@go run ./build/assetpack internal/gui/assets internal/gui/assets.zip

# Every build but the test runs takes Go's runtime with the macOS page
# release of build/darwin/footprint-overlay.sh: with Go's own, heap Go
# gave back stayed in Activity Monitor's Memory on macOS 27. It replaces
# a darwin-only file, so other systems' builds are the same with it.
OVERLAY = F=$$(sh build/footprint-overlay.sh .overlay) || exit 1;

build: assets-pack
	$(OVERLAY) go build $$F -tags "packedassets $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" -o magpie .

# CGO-disabled static build (for size/memory measurement or cross-builds without CGO).
# Note: on Apple Silicon Macs, use `make build` so CoreML hardware acceleration is enabled.
cli: assets-pack
	$(OVERLAY) CGO_ENABLED=0 go build $$F -tags "packedassets $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" -o magpie .

test:
	go vet ./... && go test ./...

clean:
	rm -rf magpie magpie.app dist .overlay internal/gui/assets.zip

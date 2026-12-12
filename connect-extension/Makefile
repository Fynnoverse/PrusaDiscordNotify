# Build, test and package the Discord Notify extension for Prusa Connect.
#
#   make core      fetch the pinned Prusa Connect checkout into .core/ (the SDK)
#   make check     Go vet and tests
#   make release   the release directory in release/, for a manual install
#
# Until the Prusa Connect SDK is published, the module builds against a
# checkout of Prusa Connect at CORE_REF. Keep it equal to core-ref in
# ../.github/workflows/release-connect.yml and to require.core in module.yaml.

CORE_REPO ?= https://github.com/prusa3d/prusa-connect.git
CORE_REF ?= v0.1.0-beta.3
CORE := .core

NAME := $(shell sed -n 's/^name:[[:space:]]*//p' module.yaml | head -1)
PLATFORMS := linux_arm64 linux_amd64 windows_amd64
RELEASE := release

.PHONY: core check release

$(CORE)/.git:
	git -c advice.detachedHead=false clone --quiet --depth 1 --filter=blob:none --branch $(CORE_REF) $(CORE_REPO) $(CORE)

core: $(CORE)/.git

check: | $(CORE)/.git
	go vet ./...
	go test ./...

# The marketplace builder builds the binaries itself; this target is for
# installing by hand with `prusa-connect module add ... -from release`.
release: check
	mkdir -p $(RELEASE)
	cp module.yaml openapi.json README.md CHANGELOG.md $(RELEASE)/
	@for platform in $(PLATFORMS); do \
		goos=$${platform%%_*}; goarch=$${platform#*_}; \
		binary=$(NAME)_$$platform; [ $$goos = windows ] && binary=$$binary.exe; \
		echo "building $$binary"; \
		CGO_ENABLED=0 GOOS=$$goos GOARCH=$$goarch go build -trimpath -ldflags='-s -w' -o $(RELEASE)/$$binary . || exit 1; \
	done

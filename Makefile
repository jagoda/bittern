PYTHON ?= python3
GO ?= go
SCHEMA_VALIDATOR = tests/checks/validate_config.py
AGENT_DIR = agent
# Indirect reference: make -n must print this recipe, not execute it because the
# shell line also contains a recursive make invocation.
SUBMAKE = $(MAKE)

.PHONY: help check schema link-check style-check bundle-check qemu-test qemu-firstboot assets test render detect render-poc status ui-test bitternd apply-test first-boot-poc

help:
	@printf '%s\n' \
		'Bittern repository tasks:' \
		'' \
		'  make check       Run every local check (link, schema, style, bundle, test)' \
		'  make schema      Validate the schema example and fixture suite' \
		'  make link-check  Check Markdown links and component READMEs' \
		'  make style-check Check Markdown style rules' \
		'  make bundle-check Check the pinned Frigate fixture manifest' \
		'  make qemu-test   Boot the two-NIC QEMU harness and run its tests' \
		'  make qemu-firstboot  Run first boot, the TLS wizard and one camera in QEMU' \
		'  make test        Run the Go tests offline (go test ./...)' \
		'  make render      Run the golden render suite' \
		'  make status      Run the status contract and golden tests' \
		'  make ui-test     Run the first-run wizard and status page tests' \
		'  make detect      Print the read-only hardware inventory and proposal' \
		'  make render-poc  Render CONFIG=... into OUT=...' \
		'  make apply-test  Run the apply and first-boot tests' \
		'  make first-boot-poc FIRST_BOOT_ROOT=...  Run first boot offline in a temp root' \
		'  make bitternd    Build the daemon into agent/bin' \
		'  make assets      Regenerate the embedded templates, defaults, schema, and UI assets' \
		'  make help        Show this help' \
		'' \
		'Checks run offline. make check needs Python 3, PyYAML, jsonschema, make and Go;' \
		'make test and make render need the Go toolchain.'

schema:
	@$(PYTHON) $(SCHEMA_VALIDATOR) schema/examples/four-cameras.yaml
	@$(PYTHON) $(SCHEMA_VALIDATOR) --suite tests/schema/cases.json

link-check:
	@$(PYTHON) tests/checks/link_check.py

style-check:
	@$(PYTHON) tests/checks/style_check.py

check:
	@status=0; \
	$(PYTHON) tests/checks/link_check.py || status=1; \
	$(PYTHON) $(SCHEMA_VALIDATOR) schema/examples/four-cameras.yaml || status=1; \
	$(PYTHON) $(SCHEMA_VALIDATOR) --suite tests/schema/cases.json || status=1; \
	$(PYTHON) tests/checks/style_check.py || status=1; \
	$(PYTHON) tests/fixtures/frigate/check.py || status=1; \
	$(SUBMAKE) test || status=1; \
	exit $$status

bundle-check:
	@$(PYTHON) tests/fixtures/frigate/check.py

qemu-test:
	@$(PYTHON) tests/qemu/run.py test

qemu-firstboot:
	@$(PYTHON) tests/qemu/run.py firstboot

# The Go module is under agent/, while templates/, defaults/, schema/ and ui/ live
# at the repository root. go:embed cannot reach outside the module, so copy the
# repository-owned inputs into agent/internal/assets/ before every Go command.
assets:
	@agent/scripts/sync-assets.sh

test: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) test -count=1 ./...

render: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) test -count=1 ./internal/render -run 'TestGolden|TestDiffDetectsOneCharacterDrift'

status: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) test -count=1 ./internal/status

ui-test: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) test -count=1 ./internal/ui

detect: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) run ./cmd/bittern detect

render-poc: assets
	@test -n "$(CONFIG)" || { printf '%s\n' 'render-poc needs CONFIG=... OUT=...' >&2; exit 2; }
	@test -n "$(OUT)" || { printf '%s\n' 'render-poc needs CONFIG=... OUT=...' >&2; exit 2; }
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) run ./cmd/bittern render --config "$(abspath $(CONFIG))" --out "$(abspath $(OUT))"

bitternd: assets
	@mkdir -p $(AGENT_DIR)/bin
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) build -trimpath -ldflags='-s -w' -o bin/bitternd ./cmd/bitternd

FIRST_BOOT_ROOT ?= build/first-boot

apply-test: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) test -count=1 ./internal/apply ./internal/firstboot

first-boot-poc: assets
	@cd $(AGENT_DIR) && CGO_ENABLED=0 GOPROXY=off GOFLAGS=-mod=vendor $(GO) run ./cmd/bittern first-boot --offline \
		--state-root "$(abspath $(FIRST_BOOT_ROOT))/state" \
		--config-root "$(abspath $(FIRST_BOOT_ROOT))/etc" \
		--live-root "$(abspath $(FIRST_BOOT_ROOT))/live"

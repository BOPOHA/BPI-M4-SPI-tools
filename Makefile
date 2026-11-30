.DEFAULT_GOAL := help
export PYTHONDONTWRITEBYTECODE := 1
export CGO_ENABLED := 0
export GOTOOLCHAIN := local
COPR_CLI ?= copr-cli
PROJECT := vorona/bpi-m4
PACKAGE := bpi-m4-spi-tools
GO ?= go
.PHONY: help configure build tools test vet clean
help:
	@echo 'make configure; make build; make test; make tools; make clean'
	@echo 'Native COPR RPM; local static Go tools; no firmware build.'
configure:
	@set -eu; registered=$$("$(COPR_CLI)" list-package-names "$(PROJECT)"); \
	action=add-package-scm; \
	if printf '%s\n' "$$registered" | grep -Fxq "$(PACKAGE)"; then action=edit-package-scm; fi; \
	"$(COPR_CLI)" "$$action" --clone-url https://github.com/BOPOHA/BPI-M4-SPI-tools.git \
	  --commit main --spec packaging/bpi-m4-spi-tools.spec --method make_srpm \
	  --name "$(PACKAGE)" --webhook-rebuild off "$(PROJECT)"
build:
	"$(COPR_CLI)" build-package --nowait -r fedora-45-aarch64 --name "$(PACKAGE)" "$(PROJECT)"
# Userspace-only local build, following hamsterd's portable Go pattern.
tools:
	mkdir -p bin
	$(GO) build -buildvcs=false -trimpath -ldflags='-s -w' -o bin/bpi-m4-spi-image ./cmd/bpi-m4-spi-image
vet:
	$(GO) vet ./cmd/bpi-m4-spi-image
test: vet
	bash -n scripts/bpi-m4-spi
	python3 -m unittest discover -s tests -p 'test_spi_update.py' -v

clean:
	rm -rf -- bin cache work out
	find tests -type d -name __pycache__ -prune -exec rm -rf -- {} +

# Runs only in COPR's isolated SCM source worker.
.PHONY: srpm
DNF ?= dnf
srpm:
	$(DNF) install -y rpm-build git-core tar gzip
	set -eu; source_dir=$$(mktemp -d); \
	trap 'rm -rf -- "$$source_dir"' EXIT; \
	git -c safe.directory="$(CURDIR)" archive --format=tar --prefix=bpi-m4-spi-tools/ HEAD | gzip -n >"$$source_dir/bpi-m4-spi-tools.tar.gz"; \
	git -c safe.directory="$(CURDIR)" rev-parse --short=12 HEAD >"$$source_dir/source-revision"; \
	rpmbuild -bs --nodeps --target aarch64 --define "_sourcedir $$source_dir" --define "_srcrpmdir $(outdir)" "$(spec)"

PYTHON ?= python3
SCHEMA_VALIDATOR = tests/checks/validate_config.py

.PHONY: help check schema link-check style-check bundle-check qemu-test

help:
	@printf '%s\n' \
		'Bittern repository tasks:' \
		'' \
		'  make check       Run every local check (link, schema, style, bundle)' \
		'  make schema      Validate the schema example and fixture suite' \
		'  make link-check  Check Markdown links and component READMEs' \
		'  make style-check Check Markdown style rules' \
		'  make bundle-check Check the pinned Frigate fixture manifest' \
		'  make qemu-test   Boot the two-NIC QEMU harness and run its tests' \
		'  make help        Show this help' \
		'' \
		'Checks run offline and need Python 3, PyYAML, jsonschema, and make.'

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
	exit $$status

bundle-check:
	@$(PYTHON) tests/fixtures/frigate/check.py

qemu-test:
	@$(PYTHON) tests/qemu/run.py test
